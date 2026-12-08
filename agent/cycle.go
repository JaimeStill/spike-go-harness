package agent

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	reasonMaxTokens = protocol.IncompleteReason("max_tokens")

	codeUnsupportedToolUse = "UnsupportedToolUse"

	invalidArguments = "invalid_arguments"
)

type cycle struct {
	agent   Agent
	in      Answer
	scratch *os.Root
	at      store.Position
	items   []protocol.Item
	tools   toolset
	tasks   *task.Group
	stream  *stream
	final   *ToolResult

	replied    bool
	begun      bool
	conflicted bool
}

func (c *cycle) answer(ctx context.Context, cycling func(context.Context, *cycle) (Result, error)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("agent: %w", err)
	}
	var err error
	if c.scratch, err = c.in.Session.Scratch(); err != nil {
		return Result{}, fmt.Errorf("agent: %w", err)
	}
	defer func() { _ = c.scratch.Close() }()
	ctx, c.tasks = task.NewGroup(ctx, task.Options{Limit: c.agent.MaxTasks, OnEnd: c.stream.taskEnds.add})
	defer c.tasks.Stop()
	defer c.stream.taskEnds.close()
	c.at = c.in.Session.Position()
	c.items = c.in.Session.Items()
	c.replied = c.in.Session.Unfinished() && endsInReply(c.in.Session.Branch())
	r, err := cycling(ctx, c)
	if err != nil {
		return Result{}, err
	}
	return r, c.finish(ctx, r)
}

func (c *cycle) run(ctx context.Context) (Result, error) {
	if err := c.open(ctx); err != nil {
		return Result{}, err
	}
	return c.loop(ctx)
}

func (c *cycle) open(ctx context.Context) error {
	waiting, stranded := c.unanswered()
	if len(waiting) > 0 {
		return fmt.Errorf("%w: %d", ErrPending, len(waiting))
	}
	if len(stranded) > 0 {
		return strandedError(stranded)
	}
	var err error
	c.tools, err = c.agent.tools(ctx)
	return err
}

func (c *cycle) unanswered() (waiting, stranded []protocol.FunctionCall) {
	for _, open := range c.in.Session.Unanswered() {
		if open.State == session.Waiting {
			waiting = append(waiting, open.Call)
		} else {
			stranded = append(stranded, open.Call)
		}
	}
	return waiting, stranded
}

func strandedError(calls []protocol.FunctionCall) error {
	return fmt.Errorf("agent: the session can't go on: %d of its calls have no output and wait on nothing, the first %q of tool %s",
		len(calls), calls[0].CallID, calls[0].Name)
}

func (c *cycle) input(ctx context.Context, call int) ([]protocol.Item, error) {
	added := copyItems(c.tasks.Take())
	if call == 1 {
		added = append(added, c.in.Input...)
	}
	if c.in.Before != nil {
		before, err := c.in.Before(ctx, call)
		if err != nil {
			return nil, fmt.Errorf("agent: before model call %d: %w", call, err)
		}
		added = append(added, copyItems(before)...)
	}
	if open := session.Unanswered(added); len(open) > 0 {
		return nil, fmt.Errorf("agent: model call %d's input holds call %q of tool %s with no output", call, open[0].CallID, open[0].Name)
	}
	return added, nil
}

func (c *cycle) gather(ctx context.Context, call int) (added []protocol.Item, goOn bool, err error) {
	for {
		select {
		case <-c.in.Wake:
		default:
		}
		if added, err = c.input(ctx, call); err != nil || len(added) > 0 || !c.replied {
			return added, true, err
		}
		if goOn, err = c.wait(ctx, 0); err != nil || !goOn {
			return nil, false, err
		}
	}
}

func (c *cycle) loop(ctx context.Context) (Result, error) {
	for call := 1; ; call++ {
		if call > c.agent.MaxCalls {
			return Result{}, fmt.Errorf("%w, %d", ErrMaxCalls, c.agent.MaxCalls)
		}
		added, goOn, err := c.gather(ctx, call)
		if err != nil || !goOn {
			return Result{}, err
		}
		if err := c.store(ctx, itemData(added)...); err != nil {
			return Result{}, fmt.Errorf("agent: store model call %d's input: %w", call, err)
		}
		start := time.Now()
		resp, err := c.generate(ctx, call)
		if err != nil {
			return Result{}, fmt.Errorf("agent: model call %d: %w", call, err)
		}
		turn := Turn{Call: call, Input: added, Output: resp.Output, Usage: resp.Usage, Model: resp.Model, Took: time.Since(start)}
		calls := quoteArguments(resp.Output)
		for _, fc := range calls {
			if err := c.call(ctx, &turn, fc); err != nil {
				return Result{}, fmt.Errorf("agent: model call %d's tool %s: %w", call, fc.Name, err)
			}
		}
		if err := c.storeTurn(ctx, turn); err != nil {
			return Result{}, fmt.Errorf("agent: store model call %d's turn: %w", call, err)
		}
		if err := c.stream.emit(ctx, TurnEnd{Turn: turn}); err != nil {
			return Result{}, fmt.Errorf("agent: model call %d's turn: %w", call, err)
		}
		if turn.stopped() {
			return c.stop(ctx, Result{Response: resp, Pending: turn.Pending, Suspended: turn.Suspended})
		}
		if c.final != nil {
			return c.stop(ctx, Result{Response: resp, Final: c.final})
		}
		if len(calls) == 0 {
			if c.forced() {
				return Result{}, fmt.Errorf("agent: model call %d: the response calls no tool, though the request required one", call)
			}
			goOn, err := c.wait(ctx, call)
			if err != nil {
				return Result{}, err
			}
			if !goOn {
				return Result{Response: resp}, nil
			}
		}
	}
}

func (c *cycle) wait(ctx context.Context, call int) (bool, error) {
	if running, ready := c.tasks.State(); running > 0 && !ready {
		if call >= c.agent.MaxCalls {
			return false, fmt.Errorf("%w, %d, with %d tasks running", ErrMaxCalls, c.agent.MaxCalls, running)
		}
		if err := c.stream.emit(ctx, Waiting{Running: running}); err != nil {
			return false, fmt.Errorf("agent: waiting on tasks: %w", err)
		}
	}
	goOn, err := c.tasks.Wait(ctx, c.in.Wake)
	if err != nil {
		return false, fmt.Errorf("agent: %w", err)
	}
	return goOn, nil
}

func (c *cycle) stop(ctx context.Context, r Result) (Result, error) {
	ended, err := c.tasks.Settle(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("agent: waiting for the last tasks: %w", err)
	}
	r.Ended = ended
	return r, nil
}

func (c *cycle) generate(ctx context.Context, call int) (*protocol.Response, error) {
	input := sendable(c.items)
	req := &protocol.Request{
		Model:             c.agent.Model,
		Instructions:      c.agent.Instructions,
		Input:             input,
		Tools:             c.tools.specs,
		Reasoning:         c.agent.Reasoning,
		MaxOutputTokens:   c.agent.MaxOutputTokens,
		ParallelToolCalls: c.agent.ParallelToolCalls,
	}
	if c.forced() {
		req.ToolChoice = protocol.ToolChoiceRequired
	}
	for repeats := 0; ; repeats++ {
		resp, err := c.send(ctx, call, req)
		if err == nil {
			return resp, nil
		}
		unparsed := parseError(err)
		if repeats >= c.agent.MaxRepeats || ctx.Err() != nil || !unparsed && !brokenStream(err) {
			return nil, err
		}
		if err := c.stream.emit(ctx, Repeat{Call: call, Cause: err}); err != nil {
			return nil, err
		}
		if unparsed {
			req.Input = append(slices.Clip(input), askAgain(c.forced()))
		}
	}
}

func (c *cycle) send(ctx context.Context, call int, req *protocol.Request) (*protocol.Response, error) {
	var acc protocol.Accumulator
	for e, err := range c.agent.Client.GenerateStream(ctx, req) {
		if err != nil {
			if c.forced() && refusesForcing(err) {
				return nil, fmt.Errorf("%w: %w", ErrForcingRefused, err)
			}
			return nil, nameClientTimeout(ctx, err)
		}
		if err := acc.Add(e); err != nil {
			return nil, err
		}
		if err := c.stream.emit(ctx, ModelEvent{Call: call, Event: e}); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp := acc.Response()
	switch resp.Status {
	case protocol.StatusCompleted:
		return resp, nil
	case protocol.StatusFailed:
		if resp.Error != nil {
			return nil, &failedResponse{code: resp.Error.Code, message: resp.Error.Message}
		}
		return nil, errors.New("response failed")
	case protocol.StatusIncomplete:
		if resp.IncompleteDetails == nil {
			return nil, errors.New("response incomplete")
		}
		switch reason := resp.IncompleteDetails.Reason; reason {
		case protocol.ReasonMaxOutputTokens, reasonMaxTokens:
			return nil, fmt.Errorf("response incomplete: %s: %w", reason, ErrMaxOutputTokens)
		default:
			return nil, fmt.Errorf("response incomplete: %s", reason)
		}
	}
	return nil, fmt.Errorf("response ended in status %q", resp.Status)
}

func (c *cycle) forced() bool {
	return c.agent.FinalTool != ""
}

func refusesForcing(err error) bool {
	if u, ok := errors.AsType[*format.UnsupportedError](err); ok {
		return u.Declared && u.Feature == "tool choice" && u.Value == string(protocol.ToolChoiceRequired)
	}
	e, ok := errors.AsType[*ai.APIError](err)
	return ok && e.Code == codeUnsupportedToolUse
}

func (c *cycle) call(ctx context.Context, turn *Turn, fc protocol.FunctionCall) error {
	if err := c.stream.emit(ctx, ToolCall{Call: fc}); err != nil {
		return err
	}
	k, err := c.check(ctx, fc)
	if err != nil {
		return err
	}
	if k.effect == policy.Ask {
		turn.Pending = append(turn.Pending, session.Pending{Call: fc, Arguments: k.args, Value: k.value, Always: k.always})
		return nil
	}
	return c.execute(ctx, turn, fc, k)
}

func (c *cycle) execute(ctx context.Context, turn *Turn, fc protocol.FunctionCall, k checked) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	out, came := c.output(ctx, k, fc)
	if came == suspended {
		turn.Suspended = append(turn.Suspended, fc)
		return ctx.Err()
	}
	if came == succeeded && fc.Name == c.agent.FinalTool && c.final == nil {
		c.final = &ToolResult{Call: fc, Output: out}
	}
	return c.answered(ctx, turn, fc, out)
}

func (c *cycle) answered(ctx context.Context, turn *Turn, fc protocol.FunctionCall, out protocol.FunctionCallOutput) error {
	if err := c.stream.emit(ctx, ToolResult{Call: fc, Output: out}); err != nil {
		return err
	}
	turn.ToolOutputs = append(turn.ToolOutputs, out)
	return nil
}

type checked struct {
	tool   offered
	effect policy.Effect
	args   jsontext.Value
	value  string
	always *policy.Rule
	refuse error
}

func (c *cycle) check(ctx context.Context, fc protocol.FunctionCall) (checked, error) {
	t, ok := c.tools.byName[fc.Name]
	if !ok {
		return checked{refuse: fmt.Errorf("unknown tool %q; the tools are %s", fc.Name, c.tools.names())}, nil
	}
	args := jsontext.Value(fc.Arguments)
	if fc.Arguments == "" {
		args = jsontext.Value("{}")
	}
	malformed := checked{refuse: fmt.Errorf("malformed arguments for tool %s: not a JSON object", fc.Name)}
	if !isObject(args) {
		return malformed, nil
	}
	if t.Normalize != nil {
		normal, err := t.Normalize(ctx, args)
		if err != nil {
			return checked{refuse: err}, nil
		}
		if !isObject(normal) {
			return malformed, nil
		}
		args = normal
	}
	call := policy.Call{Tool: t.Name, Key: t.Key, Arguments: slices.Clone(args)}
	if t.trusted {
		call.Facts = t.Facts
	} else {
		call.Hints = t.Facts
	}
	k := checked{tool: t, args: args}
	if t.Key != "" {
		k.value, _ = call.Value(t.Key)
	}
	if rule, ok := policy.Always(call); ok {
		k.always = &rule
	}
	if c.agent.Policy == nil {
		k.effect = policy.Default(call)
		return k, nil
	}
	effect, err := c.agent.Policy.Decide(ctx, call)
	if err != nil {
		return checked{}, fmt.Errorf("policy: %w", err)
	}
	if !effect.Valid() {
		return checked{}, fmt.Errorf("policy: effect %q, not allow, deny, or ask", effect)
	}
	k.effect = effect
	return k, nil
}

func isObject(args jsontext.Value) bool {
	return args.Kind() == jsontext.KindBeginObject && args.IsValid()
}

type outcome int

const (
	failed outcome = iota
	succeeded
	suspended
)

func (c *cycle) output(ctx context.Context, k checked, fc protocol.FunctionCall) (protocol.FunctionCallOutput, outcome) {
	refused := func(msg string) (protocol.FunctionCallOutput, outcome) {
		return protocol.FunctionCallOutput{CallID: fc.CallID, Output: errorOutput(msg, "")}, failed
	}
	switch {
	case k.refuse != nil:
		return refused(k.refuse.Error())
	case k.effect == policy.Deny:
		return refused(fmt.Sprintf("the policy denies this call of tool %s", fc.Name))
	}
	res, err := k.tool.Run(ctx, tool.Call{ID: fc.CallID, Arguments: k.args, Scratch: c.scratch})
	if errors.Is(err, tool.ErrSuspend) {
		return protocol.FunctionCallOutput{}, suspended
	}
	if err != nil {
		return refused(err.Error())
	}
	var parts []protocol.ContentPart
	for i, part := range res.Parts {
		text, ok := part.(protocol.InputText)
		if !ok {
			return refused(fmt.Sprintf("tool %s's result can't be sent: part %d is %T, not text", fc.Name, i, part))
		}
		if !utf8.ValidString(text.Text) {
			return refused(fmt.Sprintf("tool %s's result can't be sent: part %d is text that isn't valid UTF-8", fc.Name, i))
		}
		if text.Text != "" {
			parts = append(parts, text)
		}
	}
	return protocol.FunctionCallOutput{CallID: fc.CallID, OutputParts: parts}, succeeded
}

func sendable(items []protocol.Item) []protocol.Item {
	sent := slices.Clone(items)
	for i, item := range sent {
		switch item := item.(type) {
		case protocol.FunctionCall:
			item.Arguments = wrapArguments(item.Arguments)
			sent[i] = item
		case protocol.FunctionCallOutput:
			sent[i] = joinTextOutput(item)
		}
	}
	return sent
}

func wrapArguments(args string) string {
	if args == "" || isObject(jsontext.Value(args)) {
		return args
	}
	return `{"` + invalidArguments + `":` + quoteInvalid(args) + `}`
}

func joinTextOutput(out protocol.FunctionCallOutput) protocol.FunctionCallOutput {
	if out.Output != "" {
		return out
	}
	if text, ok := joinText(out.OutputParts); ok {
		out.Output, out.OutputParts = text, nil
	}
	return out
}

func joinText(parts []protocol.ContentPart) (string, bool) {
	var texts []string
	for _, part := range parts {
		text, ok := part.(protocol.InputText)
		if !ok {
			return "", false
		}
		if text.Text != "" {
			texts = append(texts, text.Text)
		}
	}
	return strings.Join(texts, "\n"), true
}

func quoteArguments(output []protocol.Item) []protocol.FunctionCall {
	var calls []protocol.FunctionCall
	for i, item := range output {
		fc, ok := item.(protocol.FunctionCall)
		if !ok {
			continue
		}
		if fc.Arguments != "" {
			fc.Arguments = quoteInvalid(fc.Arguments)
			output[i] = fc
		}
		calls = append(calls, fc)
	}
	return calls
}

func quoteInvalid(args string) string {
	if jsontext.Value(args).IsValid() {
		return args
	}
	b, _ := json.Marshal(args, jsontext.AllowInvalidUTF8(true))
	return string(b)
}

func errorOutput(msg, note string) string {
	b, _ := json.Marshal(struct {
		Error string `json:"error"`
		Note  string `json:"note,omitempty"`
	}{msg, note}, jsontext.AllowInvalidUTF8(true))
	return string(b)
}

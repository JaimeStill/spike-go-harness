package agent

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	reasonMaxTokens = protocol.IncompleteReason("max_tokens")

	codeUnsupportedToolUse = "UnsupportedToolUse"
)

type cycle struct {
	agent  Agent
	in     Answer
	tools  toolset
	tasks  *task.Group
	stream *stream
	final  *ToolResult
}

func (c *cycle) run(ctx context.Context) (Result, error) {
	if err := c.open(ctx); err != nil {
		return Result{}, err
	}
	return c.loop(ctx, slices.Clone(c.in.Items))
}

func (c *cycle) open(ctx context.Context) error {
	if p := Unanswered(c.in.Items); len(p) > 0 {
		return fmt.Errorf("%w: %d", ErrPending, len(p))
	}
	var err error
	c.tools, err = c.agent.tools(ctx)
	return err
}

func (c *cycle) loop(ctx context.Context, input []protocol.Item) (Result, error) {
	for call := 1; ; call++ {
		if call > c.agent.MaxCalls {
			return Result{}, fmt.Errorf("%w, %d", ErrMaxCalls, c.agent.MaxCalls)
		}
		select {
		case <-c.in.Wake:
		default:
		}
		added := copyItems(c.tasks.Take())
		if c.in.Before != nil {
			before, err := c.in.Before(ctx, call)
			if err != nil {
				return Result{}, fmt.Errorf("agent: before model call %d: %w", call, err)
			}
			added = append(added, copyItems(before)...)
		}
		input = append(input, added...)
		start := time.Now()
		resp, err := c.generate(ctx, call, input)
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
		input = append(input, resp.Output...)
		for _, out := range turn.ToolOutputs {
			input = append(input, out)
		}
		if err := c.stream.emit(ctx, TurnEnd{Turn: turn}); err != nil {
			return Result{}, fmt.Errorf("agent: model call %d's turn: %w", call, err)
		}
		if len(turn.Pending) > 0 || len(turn.Suspended) > 0 {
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

func (c *cycle) generate(ctx context.Context, call int, input []protocol.Item) (*protocol.Response, error) {
	input = joinTextOutputs(input)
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
		turn.Pending = append(turn.Pending, Pending{Call: fc, Arguments: k.args, Value: k.value, Always: k.always})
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
	declared := t.Facts
	declared.ScratchOnly = declared.ScratchOnly && c.in.Scratch != nil
	if t.trusted {
		call.Facts = declared
	} else {
		call.Hints = declared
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
	res, err := k.tool.Run(ctx, tool.Call{ID: fc.CallID, Arguments: k.args, Scratch: c.in.Scratch})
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

func joinTextOutputs(items []protocol.Item) []protocol.Item {
	joined := slices.Clone(items)
	for i, item := range joined {
		out, ok := item.(protocol.FunctionCallOutput)
		if !ok || out.Output != "" {
			continue
		}
		if text, ok := joinText(out.OutputParts); ok {
			out.Output, out.OutputParts = text, nil
			joined[i] = out
		}
	}
	return joined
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
		if fc.Arguments != "" && !jsontext.Value(fc.Arguments).IsValid() {
			b, _ := json.Marshal(fc.Arguments, jsontext.AllowInvalidUTF8(true))
			fc.Arguments = string(b)
			output[i] = fc
		}
		calls = append(calls, fc)
	}
	return calls
}

func errorOutput(msg, note string) string {
	b, _ := json.Marshal(struct {
		Error string `json:"error"`
		Note  string `json:"note,omitempty"`
	}{msg, note}, jsontext.AllowInvalidUTF8(true))
	return string(b)
}

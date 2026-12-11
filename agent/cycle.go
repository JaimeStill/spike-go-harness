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
	method  Method
	scratch *os.Root
	at      store.Position
	items   []protocol.Item
	tools   toolset
	tasks   *task.Group
	stream  *stream
	final   *ToolResult

	complete   bool
	lastCall   int
	settling   bool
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
	ctx, c.tasks = task.NewGroup(ctx, task.Options{Limit: c.agent.MaxTasks, OnEnd: c.stream.taskEnds.add})
	c.at = c.in.Session.Position()
	c.items = c.in.Session.Items()
	if c.in.Session.Unfinished() {
		c.takeUp(c.in.Session.Branch())
	}
	r, err := cycling(ctx, c)
	if err != nil {
		return Result{}, err
	}
	return r, c.finish(ctx, r)
}

func (c *cycle) end() {
	if c.scratch == nil {
		return
	}
	defer func() { _ = c.scratch.Close() }()
	c.stream.taskEnds.close()
	c.tasks.Stop()
}

func (c *cycle) run(ctx context.Context) (Result, error) {
	r, ended, err := c.open(ctx)
	if err != nil || ended {
		return r, err
	}
	return c.loop(ctx)
}

func (c *cycle) open(ctx context.Context) (r Result, ended bool, err error) {
	open := c.in.Session.Unanswered()
	waiting, others := byWaiting(open)
	if len(waiting) > 0 {
		return Result{}, false, fmt.Errorf("%w: %d", ErrPending, len(waiting))
	}
	if err := c.refuseStranded(others); err != nil {
		return Result{}, false, err
	}
	if err := c.announce(ctx); err != nil {
		return Result{}, false, err
	}
	if c.tools, err = c.agent.tools(ctx); err != nil {
		return Result{}, false, err
	}
	return c.settle(ctx, open, nil)
}

func (c *cycle) announce(ctx context.Context) error {
	if err := c.stream.emit(ctx, AnswerStart{Method: c.method, Unfinished: c.in.Session.Unfinished()}); err != nil {
		return fmt.Errorf("agent: yield the answer's start: %w", err)
	}
	return nil
}

func byWaiting(open []session.OpenCall) (waiting, others []session.OpenCall) {
	for _, call := range open {
		if call.State == session.Waiting {
			waiting = append(waiting, call)
		} else {
			others = append(others, call)
		}
	}
	return waiting, others
}

func (c *cycle) refuseStranded(calls []session.OpenCall) error {
	if len(calls) == 0 || c.in.Session.Unfinished() {
		return nil
	}
	return fmt.Errorf("agent: the session can't go on: %d of its calls have no output and wait on nothing, the first %q of tool %s",
		len(calls), calls[0].Call.CallID, calls[0].Call.Name)
}

func (c *cycle) input(ctx context.Context, call int) ([]protocol.Item, *protocol.Request, error) {
	added := copyItems(c.tasks.Take())
	if call == 1 {
		added = append(added, c.in.Input...)
	}
	req := c.request(added)
	for i, h := range c.agent.Hooks {
		if h.BeforeModel == nil {
			continue
		}
		items, err := h.BeforeModel(ctx, call, req)
		if err != nil {
			return nil, nil, fmt.Errorf("agent: hook %d's BeforeModel, model call %d: %w", i, call, err)
		}
		added = append(added, copyItems(items)...)
		req.Input = append(req.Input, sendable(copyItems(items))...)
	}
	if open := session.Unanswered(added); len(open) > 0 {
		return nil, nil, fmt.Errorf("agent: model call %d's input holds call %q of tool %s with no output", call, open[0].CallID, open[0].Name)
	}
	if c.forced() {
		req.ToolChoice = protocol.ToolChoiceRequired
	}
	return added, req, nil
}

func (c *cycle) request(added []protocol.Item) *protocol.Request {
	tools := slices.Clone(c.tools.specs)
	for i := range tools {
		tools[i].Parameters = slices.Clone(tools[i].Parameters)
	}
	req := &protocol.Request{
		Model:           c.agent.Model,
		Instructions:    c.agent.Instructions,
		Input:           sendable(copyItems(append(slices.Clip(c.items), added...))),
		Tools:           tools,
		Reasoning:       c.agent.Reasoning,
		MaxOutputTokens: c.agent.MaxOutputTokens,
	}
	if c.agent.ParallelToolCalls != nil {
		req.ParallelToolCalls = new(*c.agent.ParallelToolCalls)
	}
	return req
}

func (c *cycle) gather(ctx context.Context, call int) (added []protocol.Item, req *protocol.Request, goOn bool, err error) {
	for {
		select {
		case <-c.in.Wake:
		default:
		}
		if added, req, err = c.input(ctx, call); err != nil || len(added) > 0 || !c.complete {
			return added, req, true, err
		}
		if goOn, err = c.wait(ctx, 0); err != nil || !goOn {
			return nil, nil, false, err
		}
	}
}

func (c *cycle) loop(ctx context.Context) (Result, error) {
	for call := 1; ; call++ {
		if call > c.agent.MaxCalls {
			return Result{}, fmt.Errorf("%w, %d", ErrMaxCalls, c.agent.MaxCalls)
		}
		added, req, goOn, err := c.gather(ctx, call)
		if err != nil {
			return Result{}, err
		}
		if !goOn {
			return c.leave(ctx)
		}
		c.final = nil
		if err := c.store(ctx, itemData(added)...); err != nil {
			return Result{}, fmt.Errorf("agent: store model call %d's input: %w", call, err)
		}
		start := time.Now()
		resp, err := c.generate(ctx, call, req)
		if err != nil {
			return Result{}, fmt.Errorf("agent: model call %d: %w", call, err)
		}
		quoteArguments(resp.Output)
		turn := Turn{Call: call, Input: added, Output: resp.Output, Usage: resp.Usage, Model: resp.Model, Took: time.Since(start)}
		calls, err := c.storeReply(ctx, turn)
		if err != nil {
			return Result{}, fmt.Errorf("agent: store model call %d's reply: %w", call, err)
		}
		if err := c.carryOut(ctx, &turn, calls, nil); err != nil {
			return Result{}, fmt.Errorf("agent: model call %d: %w", call, err)
		}
		if r, ended, err := c.endTurn(ctx, turn, resp); err != nil || ended {
			return r, err
		}
		if len(calls) == 0 {
			if c.forced() {
				return Result{}, noToolCall(call)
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

func (c *cycle) endTurn(ctx context.Context, turn Turn, resp *protocol.Response) (r Result, ended bool, err error) {
	if err := c.stream.emit(ctx, TurnEnd{Turn: turn}); err != nil {
		return Result{}, false, fmt.Errorf("agent: yield turn %d: %w", turn.Call, err)
	}
	switch {
	case turn.stopped():
		r, err = c.stop(ctx, Result{Response: resp, Pending: turn.Pending, Suspended: turn.Suspended})
	case c.final != nil:
		r, err = c.stop(ctx, Result{Response: resp, Final: c.final})
	default:
		return Result{}, false, nil
	}
	return r, true, err
}

func (c *cycle) leave(ctx context.Context) (Result, error) {
	if !c.complete || !c.forced() || c.final != nil {
		return Result{Final: c.final}, nil
	}
	failure := noToolCall(c.lastCall)
	c.tasks.Clean()
	if err := c.store(ctx, session.End{Outcome: session.Failed}); err != nil {
		return Result{}, fmt.Errorf("%w; agent: store the answer's end: %w", failure, err)
	}
	return Result{}, failure
}

func noToolCall(call int) error {
	return fmt.Errorf("agent: model call %d: the response calls no tool, though the request required one", call)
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

func (c *cycle) generate(ctx context.Context, call int, req *protocol.Request) (*protocol.Response, error) {
	input := req.Input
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

func (c *cycle) succeed(call session.OpenCall, out protocol.FunctionCallOutput) {
	if call.Call.Name == c.agent.FinalTool && c.final == nil {
		c.final = &ToolResult{Entry: call.Entry, Call: call.Call, Output: out}
	}
}

type checked struct {
	tool   offered
	effect policy.Effect
	args   jsontext.Value
	value  string
	always *policy.Rule
	refuse error
}

func (k checked) refusal() (msg string, refused bool) {
	if k.refuse != nil {
		return k.refuse.Error(), true
	}
	if k.effect == policy.Deny {
		return fmt.Sprintf("the policy denies this call of tool %s", k.tool.Name), true
	}
	return "", false
}

func (k checked) pending(call session.OpenCall) session.Pending {
	return session.Pending{Entry: call.Entry, Call: call.Call, Arguments: k.args, Value: k.value, Always: k.always}
}

func (c *cycle) check(ctx context.Context, open session.OpenCall) (checked, error) {
	fc, args, made := open.Call, open.Arguments, open.Call.Arguments
	if args == nil && open.State == session.NeverStarted {
		var err error
		if made, err = c.beforeTool(ctx, fc); err != nil {
			return checked{}, err
		}
	}
	t, ok := c.tools.byName[fc.Name]
	if !ok {
		return checked{refuse: fmt.Errorf("unknown tool %q; the tools are %s", fc.Name, c.tools.names())}, nil
	}
	if args == nil {
		var err error
		if args, err = normalize(ctx, t, made); err != nil {
			return checked{refuse: err}, nil
		}
	}
	if !isObject(args) {
		return checked{refuse: fmt.Errorf("malformed arguments for tool %s: not a JSON object", fc.Name)}, nil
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

func normalize(ctx context.Context, t offered, made string) (jsontext.Value, error) {
	if made == "" {
		made = "{}"
	}
	args := jsontext.Value(made)
	if t.Normalize == nil || !isObject(args) {
		return args, nil
	}
	return t.Normalize(ctx, args)
}

func isObject(args jsontext.Value) bool {
	return args.Kind() == jsontext.KindBeginObject && args.IsValid()
}

type runOutcome int

const (
	failed runOutcome = iota
	succeeded
	suspended
)

func (c *cycle) toolCall(k checked, call session.OpenCall) tool.Call {
	return tool.Call{ID: call.Call.CallID, Arguments: k.args, RunKey: call.RunKey, Scratch: c.scratch}
}

func output(fc protocol.FunctionCall, do func() (tool.Result, error)) (protocol.FunctionCallOutput, runOutcome) {
	refused := func(msg string) (protocol.FunctionCallOutput, runOutcome) {
		return errorResult(fc, msg, ""), failed
	}
	res, err := do()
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

func quoteArguments(output []protocol.Item) {
	for i, item := range output {
		if fc, ok := item.(protocol.FunctionCall); ok && fc.Arguments != "" {
			fc.Arguments = quoteInvalid(fc.Arguments)
			output[i] = fc
		}
	}
}

func quoteInvalid(args string) string {
	if jsontext.Value(args).IsValid() {
		return args
	}
	b, _ := json.Marshal(args, jsontext.AllowInvalidUTF8(true))
	return string(b)
}

func errorResult(fc protocol.FunctionCall, msg, note string) protocol.FunctionCallOutput {
	b, _ := json.Marshal(struct {
		Error string `json:"error"`
		Note  string `json:"note,omitempty"`
	}{msg, note}, jsontext.AllowInvalidUTF8(true))
	return protocol.FunctionCallOutput{CallID: fc.CallID, Output: string(b)}
}

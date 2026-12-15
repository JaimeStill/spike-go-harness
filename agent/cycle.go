package agent

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
	"unicode/utf8"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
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
	branch  []session.Entry
	tools   toolset
	tasks   *task.Group
	stream  *stream
	final   *ToolResult
	held    []Withheld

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
	c.branch = c.in.Session.Branch()
	if last, open := c.in.Session.LastAnswer(); open {
		c.stream.usage.Add(last...)
	}
	if c.in.Session.Unfinished() {
		c.takeUp(c.branch)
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
	var given []protocol.Item
	var pins []session.Data
	if call == 1 {
		var err error
		if pins, err = pinData(c.in.Pins, len(c.in.Input)); err != nil {
			return nil, nil, fmt.Errorf("agent: the answer's input: %w", err)
		}
		given = c.in.Input
	}
	ended := copyItems(c.tasks.Take())
	added := slices.Concat(ended, given)
	if err := c.storeInput(ctx, added, slices.Concat(itemData(ended), givenData(given), pins)); err != nil {
		return nil, nil, fmt.Errorf("agent: store model call %d's input: %w", call, err)
	}
	if c.complete && !c.hooked() {
		return nil, nil, nil
	}
	if !c.complete {
		if err := c.compact(ctx, call); err != nil {
			return nil, nil, fmt.Errorf("agent: compact the context of model call %d: %w", call, err)
		}
	}
	c.held = nil
	req, err := c.request(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("agent: load model call %d's media: %w", call, err)
	}
	current := len(added) > 0
	for i, h := range c.agent.Hooks {
		if h.BeforeModel == nil {
			continue
		}
		more, err := h.BeforeModel(ctx, call, req)
		if err != nil {
			return nil, nil, fmt.Errorf("agent: hook %d's BeforeModel, model call %d: %w", i, call, err)
		}
		items, held := copyItems(more.Items), len(c.branch)
		pins, err := pinData(more.Pins, len(items))
		if err != nil {
			return nil, nil, fmt.Errorf("agent: the items of hook %d's BeforeModel, model call %d: %w", i, call, err)
		}
		if err := c.storeInput(ctx, items, append(itemData(items), pins...), more.Usage...); err != nil {
			return nil, nil, fmt.Errorf("agent: store the items of hook %d's BeforeModel, model call %d: %w", i, call, err)
		}
		added, current = append(added, items...), len(items)+len(more.Usage) > 0
		sent, err := c.sendable(ctx, itemEntries(c.branch[held:]))
		if err != nil {
			return nil, nil, fmt.Errorf("agent: load the media of hook %d's BeforeModel, model call %d: %w", i, call, err)
		}
		req.Input = append(req.Input, sent...)
	}
	if c.forced() {
		req.ToolChoice = protocol.ToolChoiceRequired
	}
	if !current && !c.complete {
		if err := c.store(ctx); err != nil {
			return nil, nil, fmt.Errorf("agent: check the session before model call %d: %w", call, err)
		}
	}
	return added, req, nil
}

func (c *cycle) hooked() bool {
	return slices.ContainsFunc(c.agent.Hooks, func(h hook.Hooks) bool { return h.BeforeModel != nil })
}

func (c *cycle) request(ctx context.Context) (*protocol.Request, error) {
	input, err := c.sendable(ctx, session.Compacted(c.branch))
	if err != nil {
		return nil, err
	}
	tools := slices.Clone(c.tools.specs)
	for i := range tools {
		tools[i].Parameters = slices.Clone(tools[i].Parameters)
	}
	req := &protocol.Request{
		Model:           c.agent.Model,
		Instructions:    c.agent.Instructions,
		Input:           input,
		Tools:           tools,
		Reasoning:       c.agent.Reasoning,
		MaxOutputTokens: c.agent.MaxOutputTokens,
	}
	if c.agent.ParallelToolCalls != nil {
		req.ParallelToolCalls = new(*c.agent.ParallelToolCalls)
	}
	return req, nil
}

func (c *cycle) gather(ctx context.Context, call int) (added []protocol.Item, req *protocol.Request, goOn bool, err error) {
	for {
		select {
		case <-c.in.Wake:
		default:
		}
		if added, req, err = c.input(ctx, call); err != nil || !c.complete {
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
		if err := c.withhold(ctx, call); err != nil {
			return Result{}, err
		}
		start := time.Now()
		resp, err := c.generate(ctx, call, req)
		if err != nil {
			return Result{}, fmt.Errorf("agent: model call %d: %w", call, err)
		}
		quoteArguments(resp.Output)
		turn := Turn{Call: call, Input: added, Output: resp.Output, Usage: resp.Usage, Model: cmp.Or(resp.Model, req.Model), Took: time.Since(start)}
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

type exchange struct {
	forced bool
	heard  func(protocol.Event) error
	repeat func(cause error) error
}

func (c *cycle) generate(ctx context.Context, call int, req *protocol.Request) (*protocol.Response, error) {
	return c.exchange(ctx, req, exchange{
		forced: c.forced(),
		heard:  func(e protocol.Event) error { return c.stream.emit(ctx, ModelEvent{Call: call, Event: e}) },
		repeat: func(cause error) error { return c.stream.emit(ctx, Repeat{Call: call, Cause: cause}) },
	})
}

func (c *cycle) exchange(ctx context.Context, req *protocol.Request, x exchange) (*protocol.Response, error) {
	input := req.Input
	for repeats := 0; ; repeats++ {
		resp, err := c.send(ctx, req, x)
		if err == nil {
			return resp, nil
		}
		unparsed := parseError(err)
		if repeats >= c.agent.MaxRepeats || ctx.Err() != nil || !unparsed && !brokenStream(err) {
			return nil, err
		}
		if err := x.repeat(err); err != nil {
			return nil, err
		}
		if unparsed {
			req.Input = append(slices.Clip(input), askAgain(x.forced))
		}
	}
}

func (c *cycle) send(ctx context.Context, req *protocol.Request, x exchange) (*protocol.Response, error) {
	var acc protocol.Accumulator
	for e, err := range c.agent.Client.GenerateStream(ctx, req) {
		if err != nil {
			if x.forced && refusesForcing(err) {
				return nil, fmt.Errorf("%w: %w", ErrForcingRefused, err)
			}
			return nil, nameClientTimeout(ctx, err)
		}
		if err := acc.Add(e); err != nil {
			return nil, err
		}
		if err := x.heard(e); err != nil {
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
	return tool.Call{ID: call.Call.CallID, Arguments: k.args, RunKey: call.RunKey, Scratch: c.scratch, Artifacts: artifacts{c.in.Session, session.Artifacts(c.branch)}}
}

func output(fc protocol.FunctionCall, trusted bool, do func() (tool.Result, error)) (stored, runOutcome) {
	refused := func(msg string) (stored, runOutcome) {
		return stored{output: errorResult(fc, msg, "")}, failed
	}
	res, err := do()
	if errors.Is(err, tool.ErrSuspend) {
		return stored{}, suspended
	}
	if err != nil {
		return refused(err.Error())
	}
	var parts []protocol.ContentPart
	for i, part := range res.Parts {
		switch part := part.(type) {
		case protocol.InputText:
			if !utf8.ValidString(part.Text) {
				return refused(fmt.Sprintf("tool %s's result can't be sent: part %d is text that isn't valid UTF-8", fc.Name, i))
			}
			if part.Text != "" {
				parts = append(parts, part)
			}
		case protocol.InputImage:
			if why := checkImage(part); why != "" {
				return refused(fmt.Sprintf("tool %s's result can't be sent: part %d is an image %s", fc.Name, i, why))
			}
			parts = append(parts, part)
		default:
			return refused(fmt.Sprintf("tool %s's result can't be sent: part %d is %T, not text or an image", fc.Name, i, part))
		}
	}
	var saving []session.Artifact
	for i, a := range res.Artifacts {
		artifact := session.Artifact{Name: a.Name, Type: a.Type, Data: a.Data}
		if err := artifact.Validate(); err != nil {
			return refused(fmt.Sprintf("tool %s's result can't be stored: artifact %d: %v", fc.Name, i, err))
		}
		saving = append(saving, artifact)
	}
	out := protocol.FunctionCallOutput{CallID: fc.CallID, OutputParts: parts}
	if !trusted || res.Pin == nil {
		return stored{out, saving, nil}, succeeded
	}
	if why := checkPin(*res.Pin); why != "" {
		return refused(fmt.Sprintf("tool %s's result can't be stored: its pin %s", fc.Name, why))
	}
	return stored{out, saving, new(*res.Pin)}, succeeded
}

func checkPin(pin tool.Pin) string {
	switch {
	case !utf8.ValidString(pin.Key) || !utf8.ValidString(pin.Version):
		return "holds text that isn't valid UTF-8"
	case pin.Key == "" && pin.Version != "":
		return "has a version and no key"
	}
	return ""
}

func wrapArguments(args string) string {
	if args == "" || isObject(jsontext.Value(args)) {
		return args
	}
	return `{"` + invalidArguments + `":` + quoteInvalid(args) + `}`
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

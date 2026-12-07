package agent

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type cycle struct {
	agent  Agent
	in     Answer
	tools  toolset
	stream *stream
}

func (c *cycle) run(ctx context.Context, input []protocol.Item) (Result, error) {
	for call := 1; ; call++ {
		if call > c.agent.MaxCalls {
			return Result{}, fmt.Errorf("%w, %d", ErrMaxCalls, c.agent.MaxCalls)
		}
		var added []protocol.Item
		if c.in.Before != nil {
			before, err := c.in.Before(ctx, call)
			if err != nil {
				return Result{}, fmt.Errorf("agent: before model call %d: %w", call, err)
			}
			added = copyItems(before)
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
		if len(calls) == 0 || len(turn.Pending) > 0 {
			return Result{Response: resp, Pending: turn.Pending}, nil
		}
	}
}

func (c *cycle) generate(ctx context.Context, call int, input []protocol.Item) (*protocol.Response, error) {
	req := &protocol.Request{Model: c.agent.Model, Instructions: c.agent.Instructions, Input: input, Tools: c.tools.specs}
	var acc protocol.Accumulator
	for e, err := range c.agent.Client.GenerateStream(ctx, req) {
		if err != nil {
			return nil, err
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
			return nil, fmt.Errorf("response failed: %s: %s", resp.Error.Code, resp.Error.Message)
		}
		return nil, errors.New("response failed")
	case protocol.StatusIncomplete:
		if resp.IncompleteDetails != nil {
			return nil, fmt.Errorf("response incomplete: %s", resp.IncompleteDetails.Reason)
		}
		return nil, errors.New("response incomplete")
	}
	return nil, fmt.Errorf("response ended in status %q", resp.Status)
}

func (c *cycle) call(ctx context.Context, turn *Turn, fc protocol.FunctionCall) error {
	if err := c.stream.emit(ctx, ToolCall{Call: fc}); err != nil {
		return err
	}
	k, err := c.check(ctx, fc)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if k.effect == policy.Ask {
		turn.Pending = append(turn.Pending, Pending{Call: fc, Arguments: k.args, Value: k.value})
		return nil
	}
	out := c.output(ctx, k, fc)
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
	refuse string
}

func (c *cycle) check(ctx context.Context, fc protocol.FunctionCall) (checked, error) {
	t, ok := c.tools.byName[fc.Name]
	if !ok {
		return checked{refuse: fmt.Sprintf("unknown tool %q; the tools are %s", fc.Name, c.tools.names())}, nil
	}
	args := jsontext.Value(fc.Arguments)
	if fc.Arguments == "" {
		args = jsontext.Value("{}")
	}
	malformed := checked{refuse: fmt.Sprintf("malformed arguments for tool %s: not a JSON object", fc.Name)}
	if args.Kind() != jsontext.KindBeginObject {
		return malformed, nil
	}
	if t.Normalize != nil {
		normal, err := t.Normalize(ctx, args)
		if err != nil {
			return checked{refuse: err.Error()}, nil
		}
		if normal.Kind() != jsontext.KindBeginObject {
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

func (c *cycle) output(ctx context.Context, k checked, fc protocol.FunctionCall) protocol.FunctionCallOutput {
	refused := func(msg string) protocol.FunctionCallOutput {
		return protocol.FunctionCallOutput{CallID: fc.CallID, Output: errorOutput(msg)}
	}
	switch {
	case k.refuse != "":
		return refused(k.refuse)
	case k.effect == policy.Deny:
		return refused(fmt.Sprintf("the policy denies this call of tool %s", fc.Name))
	}
	res, err := k.tool.Run(ctx, tool.Call{ID: fc.CallID, Arguments: k.args, Scratch: c.in.Scratch})
	if err != nil {
		return refused(err.Error())
	}
	for i, part := range res.Parts {
		if _, ok := part.(protocol.InputText); !ok {
			return refused(fmt.Sprintf("tool %s's result can't be sent: part %d is %T, not text", fc.Name, i, part))
		}
	}
	return protocol.FunctionCallOutput{CallID: fc.CallID, OutputParts: copyParts(res.Parts)}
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

func errorOutput(msg string) string {
	b, _ := json.Marshal(struct {
		Error string `json:"error"`
	}{msg}, jsontext.AllowInvalidUTF8(true))
	return string(b)
}

package agent

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const deniedCall = "the person denied the call"

var interruptedCall = tool.ErrInterrupted.Error()

func (c *cycle) settle(ctx context.Context, open []session.OpenCall, decided map[string]Decision) (r Result, ended bool, err error) {
	if len(open) == 0 {
		return Result{}, false, nil
	}
	if err := c.confirm(ctx); err != nil {
		return Result{}, false, fmt.Errorf("agent: check the session before settling its calls: %w", err)
	}
	c.settling = true
	var turn Turn
	if err := c.carryOut(ctx, &turn, open, decided); err != nil {
		return Result{}, false, fmt.Errorf("agent: settle the session's calls: %w", err)
	}
	return c.endTurn(ctx, turn, nil)
}

func (c *cycle) carryOut(ctx context.Context, turn *Turn, calls []session.OpenCall, decided map[string]Decision) error {
	for i, call := range calls {
		if err := c.carryOutCall(ctx, turn, call, decided[call.Entry], i == len(calls)-1); err != nil {
			return fmt.Errorf("tool %s: %w", call.Call.Name, err)
		}
	}
	return nil
}

func (c *cycle) carryOutCall(ctx context.Context, turn *Turn, call session.OpenCall, d Decision, last bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if turn.Call > 0 {
		if err := c.stream.emit(ctx, ToolCall{Entry: call.Entry, Call: call.Call}); err != nil {
			return err
		}
	}
	switch {
	case call.State == session.CutOff && !c.collects(call) && !c.reruns(call):
		return c.storeOutput(ctx, turn, call, errorResult(call.Call, c.interruption(call), ""), last)
	case call.State == session.Waiting && !d.Approve:
		return c.storeOutput(ctx, turn, call, errorResult(call.Call, deniedCall, d.Note), last)
	}
	k, err := c.check(ctx, call)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if msg, refused := k.refusal(); refused {
		if call.State == session.CutOff {
			c.abandon(ctx, k, call)
			msg = interruptedCall
		}
		return c.storeOutput(ctx, turn, call, errorResult(call.Call, msg, ""), last)
	}
	if k.effect == policy.Ask && call.State == session.NeverStarted {
		return c.storeAsked(ctx, turn, k.pending(call), last)
	}
	if call.State == session.CutOff && c.collects(call) {
		return c.finishCall(ctx, turn, call, last, func() (tool.Result, error) { return k.tool.Collect(ctx, c.toolCall(k, call)) })
	}
	return c.start(ctx, turn, call, k, last)
}

func (c *cycle) collects(call session.OpenCall) bool {
	t := c.tools.byName[call.Call.Name]
	return t.trusted && t.Collect != nil
}

func (c *cycle) abandon(ctx context.Context, k checked, call session.OpenCall) {
	if k.refuse != nil || !c.collects(call) {
		return
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	_, _ = k.tool.Collect(done, c.toolCall(k, call))
}

func (c *cycle) replaySafe(call session.OpenCall) bool {
	t := c.tools.byName[call.Call.Name]
	return t.trusted && t.Facts.ReplaySafe
}

func (c *cycle) reruns(call session.OpenCall) bool {
	return c.replaySafe(call) && call.Starts <= c.agent.MaxReruns
}

func (c *cycle) interruption(call session.OpenCall) string {
	if c.replaySafe(call) && c.agent.MaxReruns > 0 {
		return fmt.Sprintf("the call was interrupted %d times and may have run", call.Starts)
	}
	return interruptedCall
}

func (c *cycle) start(ctx context.Context, turn *Turn, call session.OpenCall, k checked, last bool) error {
	if call.State != session.CutOff {
		call.RunKey = rand.Text()
	}
	if err := c.store(ctx, session.ToolStart{Entry: call.Entry, Arguments: k.args, RunKey: call.RunKey}); err != nil {
		return fmt.Errorf("store its start: %w", err)
	}
	return c.finishCall(ctx, turn, call, last, func() (tool.Result, error) { return k.tool.Run(ctx, c.toolCall(k, call)) })
}

func (c *cycle) finishCall(ctx context.Context, turn *Turn, call session.OpenCall, last bool, do func() (tool.Result, error)) error {
	out, saving, came := output(call.Call, do)
	switch came {
	case suspended:
		return c.storeSuspended(ctx, turn, call, last)
	case failed:
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	out, err := c.afterTool(ctx, call.Call, c.tellOfArtifacts(out, saving))
	if err != nil {
		return err
	}
	if came == succeeded {
		c.succeed(call, out)
	}
	return c.record(ctx, turn, call, stored{out, saving, came == succeeded && c.pinsOutput(call)}, last)
}

func (c *cycle) beforeTool(ctx context.Context, fc protocol.FunctionCall) (string, error) {
	args := fc.Arguments
	for i, h := range c.agent.Hooks {
		if h.BeforeTool == nil {
			continue
		}
		if err := h.BeforeTool(ctx, fc, &args); err != nil {
			return "", fmt.Errorf("hook %d's BeforeTool: %w", i, err)
		}
	}
	return args, nil
}

func (c *cycle) afterTool(ctx context.Context, fc protocol.FunctionCall, out protocol.FunctionCallOutput) (protocol.FunctionCallOutput, error) {
	for i, h := range c.agent.Hooks {
		if h.AfterTool == nil {
			continue
		}
		replaced := copyOutput(out)
		if err := h.AfterTool(ctx, fc, &replaced); err != nil {
			return protocol.FunctionCallOutput{}, fmt.Errorf("hook %d's AfterTool: %w", i, err)
		}
		out = copyOutput(replaced)
		out.CallID = fc.CallID
	}
	return out, nil
}

func (c *cycle) storeOutput(ctx context.Context, turn *Turn, call session.OpenCall, out protocol.FunctionCallOutput, last bool) error {
	out, err := c.afterTool(ctx, call.Call, out)
	if err != nil {
		return err
	}
	return c.record(ctx, turn, call, stored{output: out}, last)
}

type stored struct {
	output protocol.FunctionCallOutput
	saving []session.Artifact
	pinned bool
}

func (c *cycle) record(ctx context.Context, turn *Turn, call session.OpenCall, s stored, last bool) error {
	turn.ToolOutputs = append(turn.ToolOutputs, s.output)
	item := c.outputItem(call, s.output)
	item.Artifacts = s.saving
	data := []session.Data{item}
	if s.pinned {
		data = append(data, session.Pin{Entry: call.Entry})
	}
	if err := c.storeStep(ctx, *turn, last, data...); err != nil {
		return fmt.Errorf("store its output: %w", err)
	}
	if err := c.announceArtifacts(ctx, len(s.saving)); err != nil {
		return err
	}
	return c.stream.emit(ctx, ToolResult{Entry: call.Entry, Call: call.Call, Output: s.output})
}

func (c *cycle) outputItem(call session.OpenCall, out protocol.FunctionCallOutput) session.Item {
	return session.Item{Item: out, Answers: call.Entry, KeepOutput: c.keepsOutput(call)}
}

func (c *cycle) keepsOutput(call session.OpenCall) bool {
	t := c.tools.byName[call.Call.Name]
	return t.trusted && t.Facts.KeepOutput
}

func (c *cycle) pinsOutput(call session.OpenCall) bool {
	t := c.tools.byName[call.Call.Name]
	return t.trusted && t.Facts.PinOutput
}

func (c *cycle) storeAsked(ctx context.Context, turn *Turn, asked session.Pending, last bool) error {
	turn.Pending = append(turn.Pending, asked)
	stop := c.in.Session.Waiting()
	stop.Pending = append(stop.Pending, asked)
	return c.storeStop(ctx, *turn, last, stop)
}

func (c *cycle) storeSuspended(ctx context.Context, turn *Turn, call session.OpenCall, last bool) error {
	waits := session.Suspended{Entry: call.Entry, Call: call.Call}
	turn.Suspended = append(turn.Suspended, waits)
	stop := c.in.Session.Waiting()
	stop.Suspended = append(stop.Suspended, waits)
	return c.storeStop(ctx, *turn, last, stop)
}

func (c *cycle) storeStop(ctx context.Context, turn Turn, last bool, stop session.Stop) error {
	c.sortByBranch(stop)
	if err := c.storeStep(ctx, turn, last, stop); err != nil {
		return fmt.Errorf("store its stop: %w", err)
	}
	return nil
}

func (c *cycle) sortByBranch(stop session.Stop) {
	place := map[string]int{}
	for i, call := range c.in.Session.Unanswered() {
		place[call.Entry] = i
	}
	slices.SortFunc(stop.Pending, func(a, b session.Pending) int { return cmp.Compare(place[a.Entry], place[b.Entry]) })
	slices.SortFunc(stop.Suspended, func(a, b session.Suspended) int { return cmp.Compare(place[a.Entry], place[b.Entry]) })
}

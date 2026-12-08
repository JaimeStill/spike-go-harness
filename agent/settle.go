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
)

const (
	deniedCall      = "the person denied the call"
	interruptedCall = "the call was interrupted and may have run"
)

func (c *cycle) settle(ctx context.Context, open []session.OpenCall, decided map[string]Decision) (r Result, ended bool, err error) {
	if len(open) == 0 {
		return Result{}, false, nil
	}
	if err := c.confirm(ctx); err != nil {
		return Result{}, false, fmt.Errorf("agent: check the session before settling its calls: %w", err)
	}
	var turn Turn
	if err := c.carryOut(ctx, &turn, settlingOrder(open), decided); err != nil {
		return Result{}, false, fmt.Errorf("agent: settle the session's calls: %w", err)
	}
	return c.endTurn(ctx, turn, nil)
}

func settlingOrder(open []session.OpenCall) []session.OpenCall {
	states := []session.CallState{session.CutOff, session.Waiting, session.NeverStarted}
	sharing := map[string][]session.OpenCall{}
	for _, call := range open {
		sharing[call.Call.CallID] = append(sharing[call.Call.CallID], call)
	}
	for _, calls := range sharing {
		slices.SortStableFunc(calls, func(a, b session.OpenCall) int {
			return cmp.Compare(slices.Index(states, a.State), slices.Index(states, b.State))
		})
	}
	ordered := make([]session.OpenCall, len(open))
	for i, call := range open {
		id := call.Call.CallID
		ordered[i], sharing[id] = sharing[id][0], sharing[id][1:]
	}
	return ordered
}

func (c *cycle) stillOpen(call session.OpenCall) session.OpenCall {
	open := c.in.Session.Unanswered()
	if slices.ContainsFunc(open, func(o session.OpenCall) bool { return o.Entry == call.Entry }) {
		return call
	}
	if i := slices.IndexFunc(open, func(o session.OpenCall) bool { return o.Call == call.Call && o.State == call.State }); i >= 0 {
		call.Entry = open[i].Entry
	}
	return call
}

func (c *cycle) carryOut(ctx context.Context, turn *Turn, calls []session.OpenCall, decided map[string]Decision) error {
	for i, call := range calls {
		if err := c.carryOutCall(ctx, turn, c.stillOpen(call), decided[call.Entry], i == len(calls)-1); err != nil {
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
		if err := c.stream.emit(ctx, ToolCall{Call: call.Call}); err != nil {
			return err
		}
	}
	switch {
	case call.State == session.CutOff && !c.reruns(call):
		return c.storeOutput(ctx, turn, call, errorResult(call.Call, c.interruption(call), ""), last)
	case call.State == session.Waiting && !d.Approve:
		return c.storeOutput(ctx, turn, call, errorResult(call.Call, deniedCall, d.Note), last)
	}
	k, err := c.check(ctx, call.Call, call.Arguments)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if msg, refused := k.refusal(); refused {
		if call.State == session.CutOff {
			msg = interruptedCall
		}
		return c.storeOutput(ctx, turn, call, errorResult(call.Call, msg, ""), last)
	}
	if k.effect == policy.Ask && call.State == session.NeverStarted {
		p := k.pending(call.Call)
		return c.storeWait(ctx, turn, call.Call, &p, last)
	}
	return c.start(ctx, turn, call, k, last)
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
	call.State = session.CutOff
	out, came := c.output(ctx, k, call)
	switch came {
	case suspended:
		return c.storeWait(ctx, turn, call.Call, nil, last)
	case failed:
		if err := ctx.Err(); err != nil {
			return err
		}
	case succeeded:
		c.succeed(call.Call, out)
	}
	return c.storeOutput(ctx, turn, call, out, last)
}

func (c *cycle) storeOutput(ctx context.Context, turn *Turn, call session.OpenCall, out protocol.FunctionCallOutput, last bool) error {
	turn.ToolOutputs = append(turn.ToolOutputs, out)
	data := []session.Data{session.Item{Item: out}}
	misplaced := call.State != session.CutOff && lists(turn.waiting(), call.Call.CallID)
	if misplaced || last && turn.stopped() {
		data = append(data, without(c.in.Session.Waiting(), call))
	}
	if err := c.storeStep(ctx, *turn, last, data...); err != nil {
		return fmt.Errorf("store its output: %w", err)
	}
	return c.stream.emit(ctx, ToolResult{Call: call.Call, Output: out})
}

func (c *cycle) storeWait(ctx context.Context, turn *Turn, fc protocol.FunctionCall, asked *session.Pending, last bool) error {
	stop := c.in.Session.Waiting()
	if asked != nil {
		turn.Pending = append(turn.Pending, *asked)
		stop.Pending = append(stop.Pending, *asked)
	} else {
		turn.Suspended = append(turn.Suspended, fc)
		stop.Suspended = append(stop.Suspended, fc)
	}
	if err := c.storeStep(ctx, *turn, last, stop); err != nil {
		return fmt.Errorf("store its stop: %w", err)
	}
	return nil
}

func lists(s session.Stop, id string) bool {
	return slices.ContainsFunc(s.Pending, func(p session.Pending) bool { return p.Call.CallID == id }) ||
		slices.ContainsFunc(s.Suspended, func(fc protocol.FunctionCall) bool { return fc.CallID == id })
}

func without(s session.Stop, call session.OpenCall) session.Stop {
	if call.State != session.Waiting {
		return s
	}
	if i := slices.IndexFunc(s.Pending, func(p session.Pending) bool { return p.Call == call.Call }); i >= 0 {
		s.Pending = slices.Delete(s.Pending, i, i+1)
	} else if i := slices.Index(s.Suspended, call.Call); i >= 0 {
		s.Suspended = slices.Delete(s.Suspended, i, i+1)
	}
	return s
}

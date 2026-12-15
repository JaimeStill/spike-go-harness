package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func (c *cycle) store(ctx context.Context, data ...session.Data) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.keep(ctx, data...)
}

func (c *cycle) confirm(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := c.in.Session.AppendAt(context.WithoutCancel(ctx), c.at); err != nil {
		return err
	}
	return ctx.Err()
}

func (c *cycle) keep(ctx context.Context, data ...session.Data) error {
	entries, err := c.append(ctx, data...)
	if err != nil || len(entries) == 0 {
		return err
	}
	return c.stream.emit(ctx, Appended{Entries: entries})
}

func (c *cycle) append(ctx context.Context, data ...session.Data) ([]session.Entry, error) {
	idle := c.complete && usageAlone(data...)
	if !c.begun && !idle {
		data = slices.Insert(data, 0, session.Data(session.Begin{}))
	}
	entries, err := c.in.Session.AppendAt(context.WithoutCancel(ctx), c.at, data...)
	if err != nil {
		c.conflicted = errors.Is(err, store.ErrConflict)
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	for _, e := range entries {
		c.branch = append(c.branch, e.Clone())
	}
	c.stream.usage.Add(entries...)
	last := entries[len(entries)-1]
	c.at = last.Position
	if !idle {
		_, ended := last.Data.(session.End)
		c.begun, c.complete = !ended, false
	}
	return entries, nil
}

func usageAlone(data ...session.Data) bool {
	return !slices.ContainsFunc(data, func(d session.Data) bool {
		_, ok := d.(session.Usage)
		return !ok
	})
}

func itemEntries(entries []session.Entry) []session.Entry {
	var items []session.Entry
	for _, e := range entries {
		if _, ok := e.Data.(session.Item); ok {
			items = append(items, e)
		}
	}
	return items
}

func pinData(pins []hook.Pin, items int) ([]session.Data, error) {
	var data []session.Data
	for i, p := range pins {
		if p.Item < 0 || p.Item >= items {
			return nil, fmt.Errorf("pin %d names item %d, of %d", i, p.Item, items)
		}
		data = append(data, session.Pin{Ahead: items - p.Item + i, Key: p.Key, Version: p.Version})
	}
	return data, nil
}

func (c *cycle) storeInput(ctx context.Context, items []protocol.Item, pins []session.Data, used ...hook.Usage) error {
	if len(items)+len(used) == 0 {
		return nil
	}
	if open := session.Unanswered(items); len(open) > 0 {
		return fmt.Errorf("it holds call %q of tool %s with no output", open[0].CallID, open[0].Name)
	}
	data := append(itemData(items), pins...)
	for _, u := range used {
		data = append(data, session.Usage(u))
	}
	return c.store(ctx, data...)
}

func (c *cycle) storeReply(ctx context.Context, turn Turn) ([]session.OpenCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data := append(itemData(turn.Output), session.Response{Call: turn.Call, Model: turn.Model, Usage: turn.Usage, Took: turn.Took})
	if turn.replied() {
		data = c.ending(ctx, turn, data)
	}
	entries, err := c.append(ctx, data...)
	if err != nil {
		return nil, err
	}
	calls := callsMade(entries)
	return calls, c.stream.emit(ctx, Appended{Entries: entries})
}

func callsMade(entries []session.Entry) []session.OpenCall {
	var calls []session.OpenCall
	for _, e := range entries {
		item, _ := e.Data.(session.Item)
		if fc, ok := item.Item.(protocol.FunctionCall); ok {
			calls = append(calls, session.OpenCall{Entry: e.ID, Call: fc, State: session.NeverStarted})
		}
	}
	return calls
}

func (c *cycle) storeStep(ctx context.Context, turn Turn, last bool, data ...session.Data) error {
	if last {
		data = c.ending(ctx, turn, data)
	}
	return c.keep(ctx, data...)
}

func (c *cycle) ending(ctx context.Context, turn Turn, data []session.Data) []session.Data {
	outcome, ok := c.settles(turn)
	if !ok {
		return data
	}
	c.tasks.Clean()
	if ctx.Err() != nil {
		return data
	}
	return append(data, session.End{Outcome: outcome})
}

func (c *cycle) settles(turn Turn) (session.Outcome, bool) {
	if running, ready := c.tasks.State(); running > 0 || ready {
		return "", false
	}
	switch {
	case turn.stopped():
		return session.Stopped, true
	case c.final != nil, turn.replied() && !c.forced():
		return session.Finished, true
	case turn.replied(), turn.Call >= c.agent.MaxCalls:
		return session.Failed, true
	}
	return "", false
}

func (c *cycle) finish(ctx context.Context, r Result) error {
	if !c.begun && !c.complete {
		return nil
	}
	c.tasks.Clean()
	if err := c.store(ctx, session.End{Outcome: r.outcome()}); err != nil {
		return fmt.Errorf("agent: store the answer's end: %w", err)
	}
	return nil
}

func (c *cycle) breakOff(ctx context.Context) error {
	if c.conflicted || !c.begun && !c.settling {
		return nil
	}
	outcome := session.Failed
	if ctx.Err() != nil {
		outcome = session.Cancelled
	}
	closing := c.closing(outcome)
	if !c.begun && len(closing) == 0 {
		return nil
	}
	entries, err := c.append(ctx, append(closing, session.End{Outcome: outcome})...)
	if err != nil {
		return fmt.Errorf("agent: store the answer's end: %w", err)
	}
	_ = c.stream.emit(ctx, Appended{Entries: entries})
	return nil
}

func (c *cycle) closing(outcome session.Outcome) []session.Data {
	started, unstarted := "the call failed and may have run", "the answer failed and the call didn't run"
	if outcome == session.Cancelled {
		started, unstarted = "the call was cancelled and may have run", "the answer was cancelled and the call didn't run"
	}
	var data []session.Data
	for _, call := range c.in.Session.Unanswered() {
		switch call.State {
		case session.CutOff:
			data = append(data, c.outputItem(call, errorResult(call.Call, started, "")))
		case session.NeverStarted:
			data = append(data, c.outputItem(call, errorResult(call.Call, unstarted, "")))
		}
	}
	return data
}

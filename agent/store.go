package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func endsInReply(branch []session.Entry) bool {
	for _, e := range slices.Backward(branch) {
		switch e.Data.(type) {
		case session.Begin, session.End:
		case session.Response:
			return true
		default:
			return false
		}
	}
	return false
}

func (c *cycle) store(ctx context.Context, data ...session.Data) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := c.append(ctx, data...)
	if err != nil || len(entries) == 0 {
		return err
	}
	return c.stream.emit(ctx, Appended{Entries: entries})
}

func (c *cycle) append(ctx context.Context, data ...session.Data) ([]session.Entry, error) {
	if len(data) > 0 && !c.begun {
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
		if item, ok := e.Data.(session.Item); ok {
			c.items = append(c.items, item.Clone().Item)
		}
	}
	last := entries[len(entries)-1]
	_, ended := last.Data.(session.End)
	c.at, c.begun, c.replied = last.Position, !ended, false
	return entries, nil
}

func (c *cycle) storeTurn(ctx context.Context, turn Turn) error {
	data := turn.data()
	if outcome, ok := c.settles(turn); ok {
		data = append(data, session.End{Outcome: outcome})
	}
	return c.store(ctx, data...)
}

func (c *cycle) settles(turn Turn) (session.Outcome, bool) {
	if running, ready := c.tasks.State(); running > 0 || ready {
		return "", false
	}
	replied := turn.Call > 0 && len(turn.ToolOutputs) == 0 && !c.forced()
	switch {
	case turn.stopped():
		return session.Stopped, true
	case c.final != nil, replied:
		return session.Finished, true
	}
	return "", false
}

func (c *cycle) finish(ctx context.Context, r Result) error {
	if !c.begun && !c.replied {
		return nil
	}
	if err := c.store(ctx, session.End{Outcome: r.outcome()}); err != nil {
		return fmt.Errorf("agent: store the answer's end: %w", err)
	}
	return nil
}

func (c *cycle) breakOff(ctx context.Context) error {
	if !c.begun || c.conflicted {
		return nil
	}
	outcome := session.Failed
	if ctx.Err() != nil {
		outcome = session.Cancelled
	}
	entries, err := c.append(ctx, session.End{Outcome: outcome})
	if err != nil {
		return fmt.Errorf("agent: store the answer's end: %w", err)
	}
	_ = c.stream.emit(ctx, Appended{Entries: entries})
	return nil
}

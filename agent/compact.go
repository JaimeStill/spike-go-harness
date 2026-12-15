package agent

import (
	"context"
	"fmt"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
)

func (c *cycle) compact(ctx context.Context, call int) error {
	cleared, err := c.clear(ctx, call, false)
	if err != nil {
		return err
	}
	summarized, err := c.checkpoint(ctx, call)
	if err != nil || !cleared || !summarized {
		return err
	}
	_, err = c.clear(ctx, call, true)
	return err
}

func (c *cycle) clear(ctx context.Context, call int, lastResort bool) (goOn bool, err error) {
	before := c.estimate()
	if !c.agent.Compaction.Passed(before) {
		return true, nil
	}
	choose := c.agent.Compaction.Clearing
	if lastResort {
		choose = c.agent.Compaction.ClearingUnread
	}
	clearing, ok := choose(c.branch, c.keepsOutput)
	if !ok {
		return true, nil
	}
	outputs := slices.DeleteFunc(slices.Clone(c.branch), func(e session.Entry) bool { return !slices.Contains(clearing.Outputs, e.ID) })
	choice, err := c.beforeCompact(ctx, hook.Compaction{Call: call, Layer: hook.LayerClearing, LastResort: lastResort, Tokens: before}, outputs)
	if err != nil || choice.Skip {
		return false, err
	}
	if err := c.store(ctx, clearing); err != nil {
		return false, fmt.Errorf("store the clearing: %w", err)
	}
	return true, c.stream.emit(ctx, Compacted{Layer: hook.LayerClearing, Before: before, After: c.estimate()})
}

func (c *cycle) checkpoint(ctx context.Context, call int) (goOn bool, err error) {
	before := c.estimate()
	if !c.agent.Compaction.Passed(before) {
		return true, nil
	}
	summary, ok := c.agent.Compaction.Summary(c.branch, compact.Writer{
		Model: c.agent.Model, Reasoning: c.agent.Reasoning, MaxOutputTokens: c.agent.MaxOutputTokens,
	})
	if !ok {
		return true, nil
	}
	earlier, items := summary.Covers()
	choice, err := c.beforeCompact(ctx, hook.Compaction{Call: call, Layer: hook.LayerCheckpoint, Earlier: earlier, Tokens: before}, items)
	if err != nil || choice.Skip {
		return false, err
	}
	summary.Supply(choice.Summary)
	if cause := c.summarize(ctx, summary); cause != nil {
		if err := ctx.Err(); err != nil {
			return false, fmt.Errorf("summarize: %w", err)
		}
		return false, c.stream.emit(ctx, SummaryFailed{Call: call, Cause: cause})
	}
	checkpoint, used := summary.Checkpoint()
	checkpoint.Files, checkpoint.More = c.scratchFiles(ctx)
	checkpoint.Before = before
	checkpoint.After = c.estimate(session.Entry{Data: checkpoint})
	data := []session.Data{checkpoint}
	for _, u := range used {
		data = append(data, u)
	}
	if err := c.store(ctx, data...); err != nil {
		return false, fmt.Errorf("store the checkpoint: %w", err)
	}
	return true, c.stream.emit(ctx, Compacted{Layer: hook.LayerCheckpoint, Before: checkpoint.Before, After: checkpoint.After})
}

func (c *cycle) beforeCompact(ctx context.Context, what hook.Compaction, entries []session.Entry) (hook.CompactionChoice, error) {
	var choice hook.CompactionChoice
	what.Limit = c.agent.Compaction.Limit()
	for i, h := range c.agent.Hooks {
		if h.BeforeCompact == nil {
			continue
		}
		what.Items = make([]hook.StoredItem, len(entries))
		for j, e := range entries {
			what.Items[j] = hook.StoredItem{Entry: e.ID, Item: e.Data.(session.Item).Clone().Item}
		}
		if err := h.BeforeCompact(ctx, what, &choice); err != nil {
			return hook.CompactionChoice{}, fmt.Errorf("hook %d's BeforeCompact, layer %s: %w", i, what.Layer, err)
		}
	}
	return choice, nil
}

func (c *cycle) summarize(ctx context.Context, summary *compact.Summary) error {
	for req, more := summary.Request(); more; req, more = summary.Request() {
		resp, err := c.exchange(ctx, req, exchange{
			heard:  func(protocol.Event) error { return nil },
			repeat: func(error) error { return nil },
		})
		if err != nil {
			return err
		}
		if err := summary.Take(resp); err != nil {
			return err
		}
	}
	return nil
}

func (c *cycle) estimate(then ...session.Entry) int {
	return compact.Estimate(append(slices.Clip(c.branch), then...), c.agent.Instructions, c.tools.specs)
}

func (c *cycle) keepsOutput(name string) bool {
	t := c.tools.byName[name]
	return t.trusted && t.Facts.KeepOutput
}

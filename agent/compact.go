package agent

import (
	"context"
	"fmt"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

func (c *cycle) compact(ctx context.Context, call int) error {
	if err := c.clear(ctx, c.agent.Compaction.Clearing); err != nil {
		return err
	}
	if failed, err := c.checkpoint(ctx, call); err != nil || failed {
		return err
	}
	return c.clear(ctx, c.agent.Compaction.ClearingUnread)
}

func (c *cycle) clear(ctx context.Context, choose func([]session.Entry, func(string) bool) (session.Clearing, bool)) error {
	before := c.estimate()
	if !c.agent.Compaction.Passed(before) {
		return nil
	}
	clearing, ok := choose(c.branch, c.keepsOutput)
	if !ok {
		return nil
	}
	if err := c.store(ctx, clearing); err != nil {
		return fmt.Errorf("store the clearing: %w", err)
	}
	return c.stream.emit(ctx, Compacted{Layer: LayerClearing, Before: before, After: c.estimate()})
}

func (c *cycle) checkpoint(ctx context.Context, call int) (failed bool, err error) {
	before := c.estimate()
	if !c.agent.Compaction.Passed(before) {
		return false, nil
	}
	summary, ok := c.agent.Compaction.Summary(c.branch, compact.Writer{
		Model: c.agent.Model, Reasoning: c.agent.Reasoning, MaxOutputTokens: c.agent.MaxOutputTokens,
	})
	if !ok {
		return false, nil
	}
	if cause := c.summarize(ctx, summary); cause != nil {
		if err := ctx.Err(); err != nil {
			return false, fmt.Errorf("summarize: %w", err)
		}
		return true, c.stream.emit(ctx, SummaryFailed{Call: call, Cause: cause})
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
	return false, c.stream.emit(ctx, Compacted{Layer: LayerCheckpoint, Before: checkpoint.Before, After: checkpoint.After})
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

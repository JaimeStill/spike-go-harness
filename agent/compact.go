package agent

import (
	"context"
	"fmt"

	"github.com/JaimeStill/spike-go-harness/compact"
)

func (c *cycle) compact(ctx context.Context) error {
	settings, before := c.agent.Compaction, c.estimate()
	if !settings.Passed(before) {
		return nil
	}
	clearing, ok := settings.Clearing(c.branch, c.keepsOutput)
	if !ok {
		return nil
	}
	if err := c.store(ctx, clearing); err != nil {
		return fmt.Errorf("store the clearing: %w", err)
	}
	return c.stream.emit(ctx, Compacted{Layer: LayerClearing, Before: before, After: c.estimate()})
}

func (c *cycle) estimate() int {
	return compact.Estimate(c.branch, c.agent.Instructions, c.tools.specs)
}

func (c *cycle) keepsOutput(name string) bool {
	t := c.tools.byName[name]
	return t.trusted && t.Facts.KeepOutput
}

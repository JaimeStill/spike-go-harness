package agent

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/tool"
)

type offered struct {
	tool.Tool
	trusted bool
}

type toolset struct {
	byName map[string]offered
	specs  []protocol.FunctionTool
}

func (a Agent) tools(ctx context.Context) (toolset, error) {
	set := toolset{byName: map[string]offered{}}
	for i, source := range a.Trusted {
		if err := set.read(ctx, source, true); err != nil {
			return toolset{}, fmt.Errorf("agent: source Trusted[%d]: %w", i, err)
		}
	}
	for i, source := range a.Untrusted {
		if err := set.read(ctx, source, false); err != nil {
			return toolset{}, fmt.Errorf("agent: source Untrusted[%d]: %w", i, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return toolset{}, fmt.Errorf("agent: read the sources: %w", err)
	}
	if a.FinalTool != "" {
		if _, ok := set.byName[a.FinalTool]; !ok {
			return toolset{}, fmt.Errorf("agent: no source offers the final tool %q", a.FinalTool)
		}
	}
	return set, nil
}

func (s *toolset) read(ctx context.Context, source tool.Source, trusted bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tools, err := source.Tools(ctx)
	if err != nil {
		return fmt.Errorf("read its tools: %w", err)
	}
	for _, t := range tools {
		if t.Run == nil {
			panic(fmt.Sprintf("agent: Agent requires tool %q's Run", t.Name))
		}
		if _, ok := s.byName[t.Name]; ok {
			return fmt.Errorf("tool %q is already offered", t.Name)
		}
		s.byName[t.Name] = offered{Tool: t, trusted: trusted}
		s.specs = append(s.specs, protocol.FunctionTool{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	return nil
}

func (s *toolset) names() string {
	return strings.Join(slices.Sorted(maps.Keys(s.byName)), ", ")
}

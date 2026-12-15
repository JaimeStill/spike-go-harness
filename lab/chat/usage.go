package chat

import (
	"context"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

// Usage is the tokens of a session as the page shows them: how many its
// context holds, of the window it is compacted to stay within, and how many
// its requests used.
type Usage struct {
	// Context is about how many tokens the next model call on the current branch holds, as
	// compact.Estimate counts them, with the tools the session's settings give it.
	Context int `json:"context"`
	// Window is the window of the alias the session's settings name; absent when the alias compacts
	// nothing.
	Window int `json:"window,omitzero"`
	// Total is how many tokens, input and output, the session's requests used, whichever model
	// replied, on every branch. What a fork copied isn't counted.
	Total int `json:"total"`
	// Input is how many input tokens the current branch's last answer used, so far while it runs. It
	// and Output are zero until its first reply, and in a fork until its own first answer.
	Input int `json:"input"`
	// Output is how many output tokens that answer used.
	Output int `json:"output"`
}

type figures struct {
	last     string
	settings Settings
	context  int
	input    int
	output   int
}

func (s *Service) usage(ctx context.Context, sess *session.Session, branch []session.Entry, set Settings) *Usage {
	s.treeMu.Lock()
	t := s.trees[sess.ID()]
	if t == nil || !t.replied {
		s.treeMu.Unlock()
		return nil
	}
	input, output := spent(t.used)
	f := t.figures
	s.treeMu.Unlock()
	model, _ := s.alias(set.Model)
	last := ""
	if len(branch) > 0 {
		last = branch[len(branch)-1].ID
	}
	if f == nil || f.last != last || f.settings != set {
		f = &figures{last: last, settings: set, context: compact.Estimate(branch, "", s.specs(ctx, sess, model, set.Network))}
		answer, _ := sess.LastAnswer()
		f.input, f.output = spent(compact.Total(answer...))
		s.treeMu.Lock()
		t.figures = f
		s.treeMu.Unlock()
	}
	return &Usage{Context: f.context, Window: model.Compaction.Window, Total: input + output, Input: f.input, Output: f.output}
}

func (s *Service) specs(ctx context.Context, sess *session.Session, model Model, network bool) []protocol.FunctionTool {
	sources, _ := s.offered(sess, model, network, nil)
	var out []protocol.FunctionTool
	for _, source := range sources {
		tools, err := source.Tools(ctx)
		if err != nil {
			if s.Logger != nil {
				s.Logger.Warn("chat: a source's tools can't be read; the context is estimated without them", "session", sess.ID(), "error", err)
			}
			continue
		}
		for _, t := range tools {
			out = append(out, protocol.FunctionTool{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
		}
	}
	return out
}

func spent(t compact.Totals) (input, output int) {
	for _, used := range t {
		input += used.InputTokens
		output += used.OutputTokens
	}
	return input, output
}

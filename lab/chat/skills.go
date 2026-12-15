package chat

import (
	"context"
	"log/slog"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type sessionKey struct{}

// SkillReports returns what the host gives skill.Options as the Report of [Service.Skills]. It logs each
// fault to logger as a warning, with the session whose answer met it, and the source and the skill it is of.
// A nil logger logs none.
func SkillReports(logger *slog.Logger) func(context.Context, skill.Report) {
	return func(ctx context.Context, r skill.Report) {
		if logger == nil {
			return
		}
		id, _ := ctx.Value(sessionKey{}).(string)
		logger.Warn("chat: a skill or a source of skills has a fault; the answer goes on", "session", id, "source", r.Source, "skill", r.Skill, "error", r.Err)
	}
}

type skillOffer struct {
	instructions string
	tools        []protocol.FunctionTool
}

func (s *Service) answerSkills(ctx context.Context, sess *session.Session) *skill.Answer {
	none := &skill.Answer{Tools: tool.List{}}
	if s.Skills == nil {
		return none
	}
	a, err := s.Skills.Answer(ctx, sess, s.policy(sess.ID()))
	if err != nil {
		return none
	}
	report := SkillReports(s.Logger)
	for _, r := range a.Reports {
		report(ctx, r)
	}
	offer := &skillOffer{instructions: a.Instructions, tools: s.functions(ctx, sess, a.Tools)}
	s.mu.Lock()
	s.skillOffer = offer
	s.mu.Unlock()
	return a
}

func (s *Service) offeredSkills(ctx context.Context, sess *session.Session) skillOffer {
	s.mu.Lock()
	offer := s.skillOffer
	s.mu.Unlock()
	if offer != nil {
		return *offer
	}
	a := s.answerSkills(context.WithValue(ctx, sessionKey{}, sess.ID()), sess)
	return skillOffer{instructions: a.Instructions, tools: s.functions(ctx, sess, a.Tools)}
}

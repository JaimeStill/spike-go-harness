package chat

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	skillLoad    = "skill_load"
	choicePrefix = "choice_"
)

var errNoSkills = errors.New("chat: the lab has no skills")

// SkillList is the skills, whoever may run them, and the faults met as they
// were listed, each in the order skill.Library.List gives.
type SkillList struct {
	Skills []Skill      `json:"skills"`
	Faults []SkillFault `json:"faults"`
}

// Skill is one skill, as the page offers it.
type Skill struct {
	// Name is the skill's full name, source:skill, which a [Message] names it by.
	Name string `json:"name"`
	// Description is the skill's description, on one line.
	Description string `json:"description"`
	// PeopleOnly is true for a skill the model is never told of.
	PeopleOnly bool `json:"people_only"`
	// ModelOnly is true for a skill no person may run, so a message sent with it comes back.
	ModelOnly bool `json:"model_only"`
}

// SkillFault is why a skill, or a whole source of skills, isn't available, or
// what is wrong with one that is.
type SkillFault struct {
	// Source names the source.
	Source string `json:"source"`
	// Skill is the name of the skill's directory; empty when the source itself failed.
	Skill string `json:"skill,omitzero"`
	// Reason is the fault.
	Reason string `json:"reason"`
}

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
	offer := skillOffer{instructions: a.Instructions, tools: s.functions(ctx, sess, a.Tools)}
	s.mu.Lock()
	s.skillOffer = &offer
	if stale := s.bare; len(stale) > 0 {
		s.bare = map[string]bool{}
		s.wg.Go(func() { s.estimateAgain(stale) })
	}
	s.mu.Unlock()
	return a
}

func (s *Service) offeredSkills(sess *session.Session) (offer skillOffer, listed bool) {
	if s.Skills == nil {
		return skillOffer{}, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.skillOffer != nil {
		return *s.skillOffer, true
	}
	if s.ctx.Err() != nil {
		return skillOffer{}, false
	}
	id := sess.ID()
	s.bare[id] = true
	if !s.listing {
		s.listing = true
		ctx := context.WithValue(s.ctx, sessionKey{}, id)
		s.wg.Go(func() { s.answerSkills(ctx, sess) })
	}
	return skillOffer{}, false
}

func (s *Service) estimateAgain(ids map[string]bool) {
	for id := range ids {
		if s.ctx.Err() != nil {
			return
		}
		if err := s.updateStored(id); err != nil && !errors.Is(err, store.ErrNotFound) && s.ctx.Err() == nil && s.Logger != nil {
			s.Logger.Warn("chat: a session's context can't be estimated with its skills", "session", id, "error", err)
		}
	}
}

// ListSkills lists the skills as they are now, with no session, and the faults met. It waits for a
// slow source as skill.Library.List does. With no Skills there are none.
func (s *Service) ListSkills(ctx context.Context) (SkillList, error) {
	out := SkillList{Skills: []Skill{}, Faults: []SkillFault{}}
	if s.Skills == nil {
		return out, nil
	}
	skills, reports, err := s.Skills.List(ctx)
	if err != nil {
		return SkillList{}, err
	}
	for _, k := range skills {
		out.Skills = append(out.Skills, Skill(k))
	}
	for _, r := range reports {
		out.Faults = append(out.Faults, SkillFault{Source: r.Source, Skill: r.Skill, Reason: r.Err.Error()})
	}
	return out, nil
}

func (s *Service) loaded(ctx context.Context, sess *session.Session, a *answer, skills *skill.Answer) hook.Added {
	id := sess.ID()
	s.mu.Lock()
	ms := a.handed
	s.mu.Unlock()
	results, errs := make([]hook.Added, len(ms)), make([]error, len(ms))
	var wg sync.WaitGroup
	for i, m := range ms {
		wg.Go(func() { results[i], errs[i] = s.choose(ctx, skills, m) })
	}
	wg.Wait()
	var added hook.Added
	var kept []Message
	var returned []Unsent
	for i, m := range ms {
		if err := errs[i]; err != nil && (ctx.Err() == nil || !errors.Is(err, context.Cause(ctx))) {
			returned = append(returned, Unsent{Message: m, Reason: err.Error()})
			continue
		}
		kept = append(kept, m)
		for _, p := range results[i].Pins {
			p.Item += len(added.Items)
			added.Pins = append(added.Pins, p)
		}
		added.Items = append(added.Items, results[i].Items...)
	}
	if len(returned) > 0 {
		s.mu.Lock()
		a.handed, s.unsent[id] = kept, append(s.unsent[id], returned...)
		s.mu.Unlock()
		for _, u := range returned {
			if s.Logger != nil {
				s.Logger.Warn("chat: a message's skill can't be loaded; the message comes back", "session", id, "skills", u.Skills, "error", u.Reason)
			}
		}
		s.update(sess)
	}
	if ctx.Err() != nil {
		return hook.Added{}
	}
	return added
}

func (s *Service) choose(ctx context.Context, skills *skill.Answer, m Message) (hook.Added, error) {
	message := userMessage(m)
	if len(m.Skills) == 0 {
		return hook.Added{Items: []protocol.Item{message}}, nil
	}
	if err := context.Cause(ctx); err != nil {
		return hook.Added{}, err
	}
	if s.Skills == nil {
		return hook.Added{}, errNoSkills
	}
	added, err := skills.Choose(ctx, m.Skills[0], message)
	if err != nil {
		return hook.Added{}, err
	}
	if strings.TrimSpace(m.Text) == "" {
		m.Text = "/" + choiceOf(added.Items[1])
		added.Items[0] = userMessage(m)
	}
	return added, nil
}

func choiceOf(item protocol.Item) string {
	call, ok := item.(protocol.FunctionCall)
	if !ok || call.Name != skillLoad || !strings.HasPrefix(call.CallID, choicePrefix) {
		return ""
	}
	var args struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(call.Arguments), &args) != nil {
		return ""
	}
	return args.Name
}

func chosenSkill(after []session.Entry) string {
	if len(after) < 2 {
		return ""
	}
	called, _ := after[0].Data.(session.Item)
	answered, _ := after[1].Data.(session.Item)
	call, _ := called.Item.(protocol.FunctionCall)
	output, ok := answered.Item.(protocol.FunctionCallOutput)
	if !ok || answered.Answers != "" || output.CallID != call.CallID {
		return ""
	}
	return choiceOf(call)
}

func chosenSkills(branch []session.Entry) map[string]string {
	out := map[string]string{}
	for i, e := range branch {
		if !personMessage(e) {
			continue
		}
		if name := chosenSkill(branch[i+1:]); name != "" {
			out[e.ID] = name
		}
	}
	return out
}

func pinsBefore(rest []session.Entry) []session.Data {
	later := map[string]bool{}
	var pins []session.Data
	for _, e := range rest {
		later[e.ID] = true
		switch data := e.Data.(type) {
		case session.Response:
			return pins
		case session.Pin:
			if !later[data.Entry] {
				pins = append(pins, data)
			}
		}
	}
	return pins
}

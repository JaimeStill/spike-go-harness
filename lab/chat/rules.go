package chat

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/JaimeStill/spike-go-harness/policy"
)

// SessionRule is a rule in force in a session's own scope, as the page shows it.
type SessionRule struct {
	// ID identifies the rule, which [Service.Revoke] names.
	ID string `json:"id"`
	// Tool names the tool the rule applies to.
	Tool string `json:"tool"`
	// Effect is the effect of a call the rule matches.
	Effect policy.Effect `json:"effect"`
	// Values are the argument values the rule matches; empty when it covers every call of the tool.
	Values []string `json:"values"`
	// Text is the rule as the page shows it: the tool, then its values, or every call.
	Text string `json:"text"`
}

// SessionRules returns the rules in force in the own scope of the session with id,
// rules/session/<id>, in the order they were added, and never the lab's. A session the store
// doesn't hold is an error matching store.ErrNotFound.
func (s *Service) SessionRules(ctx context.Context, id string) ([]SessionRule, error) {
	if _, err := s.sessions.Open(ctx, id); err != nil {
		return nil, err
	}
	held, err := s.ownRules(id).InForce(ctx, sessionScope+id)
	if err != nil {
		return nil, fmt.Errorf("chat: reading the session's rules: %w", err)
	}
	out := make([]SessionRule, 0, len(held))
	for _, r := range held {
		out = append(out, sessionRule(r))
	}
	return out, nil
}

// Revoke ends the rule that has rule in the own scope of the session with id, in any state of the
// session, so the session's next call is decided without it, and publishes the session's summary.
// A rule not in force in the session's own scope is refused with ErrUnknownRule. A session the
// store doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Revoke(ctx context.Context, id, rule string) error {
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return err
	}
	rules := s.ownRules(id)
	held, err := rules.InForce(ctx, sessionScope+id)
	if err != nil {
		return fmt.Errorf("chat: reading the session's rules: %w", err)
	}
	if !slices.ContainsFunc(held, func(r policy.StoredRule) bool { return r.ID == rule }) {
		return ErrUnknownRule
	}
	if err := rules.Revoke(ctx, sessionScope+id, rule); err != nil {
		return fmt.Errorf("chat: revoking a rule: %w", err)
	}
	s.feed.publish(TypeUpdated, id, s.summary(sess))
	return nil
}

func (s *Service) ownRules(id string) policy.StoredRules {
	return policy.StoredRules{Streams: s.store.Streams(), Scopes: []string{sessionScope + id}}
}

func sessionRule(r policy.StoredRule) SessionRule {
	values := slices.Clone(r.Values)
	text := r.Tool + ": every call"
	if r.Argument != "" {
		text = r.Tool + ": " + strings.Join(values, ", ")
	}
	if values == nil {
		values = []string{}
	}
	return SessionRule{ID: r.ID, Tool: r.Tool, Effect: r.Effect, Values: values, Text: text}
}

package policy

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	ruleKind          = "policy/rule"
	ruleVersion       = 1
	revocationKind    = "policy/revocation"
	revocationVersion = 1
)

type rulePayload struct {
	ID       string   `json:"id"`
	Tool     string   `json:"tool"`
	Argument string   `json:"argument,omitzero"`
	Values   []string `json:"values,omitempty"`
	Effect   Effect   `json:"effect"`
}

type revocationPayload struct {
	Rule string `json:"rule"`
}

func encodeRule(r StoredRule) (store.Record, error) {
	payload, err := json.Marshal(rulePayload{ID: r.ID, Tool: r.Tool, Argument: r.Argument, Values: r.Values, Effect: r.Effect})
	return store.Record{Kind: ruleKind, Version: ruleVersion, Payload: payload}, err
}

func encodeRevocation(id string) (store.Record, error) {
	payload, err := json.Marshal(revocationPayload{Rule: id})
	return store.Record{Kind: revocationKind, Version: revocationVersion, Payload: payload}, err
}

func decode(r store.Record, version int, payload any) error {
	if r.Version != version {
		return fmt.Errorf("kind %q has version %d; want %d", r.Kind, r.Version, version)
	}
	if err := json.Unmarshal(r.Payload, payload, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("kind %q: %w", r.Kind, err)
	}
	return nil
}

type scopeRules struct {
	at      store.Position
	ids     map[string]bool
	inForce []StoredRule
}

func (s *scopeRules) apply(stored store.Stored) error {
	s.at = stored.Position
	switch stored.Kind {
	case ruleKind:
		var p rulePayload
		if err := decode(stored.Record, ruleVersion, &p); err != nil {
			return err
		}
		return s.add(StoredRule{
			Tool: p.Tool, Argument: p.Argument, Values: p.Values, Effect: p.Effect,
			ID: p.ID,
		})
	case revocationKind:
		var p revocationPayload
		if err := decode(stored.Record, revocationVersion, &p); err != nil {
			return err
		}
		return s.revoke(p.Rule)
	default:
		return fmt.Errorf("unknown kind %q", stored.Kind)
	}
}

func (s *scopeRules) add(r StoredRule) error {
	if r.ID == "" {
		return errors.New("a rule has no id")
	}
	if s.ids[r.ID] {
		return fmt.Errorf("a second rule has the id %q", r.ID)
	}
	if err := r.validate(); err != nil {
		return err
	}
	s.ids[r.ID] = true
	s.inForce = append(s.inForce, r)
	return nil
}

func (s *scopeRules) revoke(id string) error {
	if !s.ids[id] {
		return fmt.Errorf("it revokes %q, which no rule before it has as its id", id)
	}
	s.inForce = slices.DeleteFunc(s.inForce, func(r StoredRule) bool { return r.ID == id })
	return nil
}

func (s *scopeRules) rules() Rules {
	rules := make(Rules, len(s.inForce))
	for i, r := range s.inForce {
		rules[i] = r.Rule
	}
	return rules
}

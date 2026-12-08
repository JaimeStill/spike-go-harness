package policy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/JaimeStill/spike-go-harness/store"
)

// ErrUnknownRule is the error that revoking a rule its scope never held matches.
var ErrUnknownRule = errors.New("policy: unknown rule")

// StoredRules is a Policy over rules kept in streams. Each scope is a stream that the host names,
// such as rules/project, and that holds only rules; a missing stream is a scope with no rules.
// Nothing is cached, so a change made through any process bears on the next decision.
//
// A scope's records have two kinds, both at version 1, and each payload is a JSON object:
//
//   - policy/rule is a rule: its id, tool, and effect, and, unless it matches every call of the tool,
//     its argument and values.
//   - policy/revocation ends the rule whose id is its rule.
//
// A scope is unreadable when it holds a record of another kind or a newer version, one with a member
// not named here, a rule that Add refuses, two rules with one id, or a revocation of no rule before
// it. Every method that reads the scope then fails, so a rule is never skipped or read as a broader
// one.
//
// Every method panics when Streams is nil or Scopes is empty.
type StoredRules struct {
	// Streams holds the scopes' streams. It is required.
	Streams store.Streams
	// Scopes names the scopes, nearest first. At least one is required. One named twice counts at its
	// nearest place.
	Scopes []string
}

// StoredRule is a rule in a scope.
type StoredRule struct {
	Rule
	// ID identifies the rule for good, and no other rule ever has it.
	ID string
}

// Decide returns the effect the scopes' rules give call. A matching deny in any scope wins, however
// specific a nearer allow is. Otherwise the nearest scope with a matching rule decides alone, in the
// order of Rules, and a call no scope's rule matches takes its Default. Decide reads every scope
// first, and a scope it can't read is an error, whatever the others hold.
func (s StoredRules) Decide(ctx context.Context, call Call) (Effect, error) {
	s.require("Decide")
	var decided Effect
	for _, scope := range s.Scopes {
		held, err := s.read(ctx, scope)
		if err != nil {
			return "", err
		}
		effect, err := held.rules().match(call)
		if err != nil {
			return "", err
		}
		if effect == Deny || decided == "" {
			decided = effect
		}
	}
	if decided == "" {
		return Default(call), nil
	}
	return decided, nil
}

// InForce returns the rules added to scope and not revoked, in the order they were added. The scope
// must be one of Scopes.
func (s StoredRules) InForce(ctx context.Context, scope string) ([]StoredRule, error) {
	s.require("InForce")
	if err := s.among(scope); err != nil {
		return nil, err
	}
	held, err := s.read(ctx, scope)
	return held.inForce, err
}

// Add adds rule to scope, which must be one of Scopes, and returns the rule's id. When an equal rule
// is in force there, its values in any order, Add stores nothing and returns that rule's id, so
// revoking one id ends the rule. A rule equal to a revoked one is added anew, under a new id.
//
// Add refuses a rule with no Tool, with an Effect that isn't Allow, Deny, or Ask, with an Argument
// and no Values, with Values and no Argument, or with text that isn't valid UTF-8.
//
// When another append comes first, Add reads the scope again and retries until ctx ends. After an
// error the rule may be stored, as store.Streams says of Append, and adding it again is safe.
func (s StoredRules) Add(ctx context.Context, scope string, rule Rule) (id string, err error) {
	s.require("Add")
	if err := rule.validate(); err != nil {
		return "", fmt.Errorf("policy: adding a rule to scope %q: %w", scope, err)
	}
	added := StoredRule{Rule: rule, ID: uuid.NewV7().String()}
	record, err := encodeRule(added)
	if err != nil {
		return "", fmt.Errorf("policy: adding a rule to scope %q: %w", scope, err)
	}
	err = s.append(ctx, scope, record, func(held scopeRules) (bool, error) {
		id = added.ID
		i := slices.IndexFunc(held.inForce, func(r StoredRule) bool { return r.equal(rule) })
		if i >= 0 {
			id = held.inForce[i].ID
		}
		return i < 0, nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// Revoke ends the rule in scope that has id; the scope must be one of Scopes. Revoking a rule already
// revoked stores nothing and succeeds. An id the scope never held is an error matching
// ErrUnknownRule, since the rule may be in force in another scope.
//
// When another append comes first, Revoke reads the scope again and retries until ctx ends. After an
// error the rule may be revoked, as store.Streams says of Append, and revoking it again is safe.
func (s StoredRules) Revoke(ctx context.Context, scope, id string) error {
	s.require("Revoke")
	record, err := encodeRevocation(id)
	if err != nil {
		return fmt.Errorf("%w: scope %q can't hold %q: %w", ErrUnknownRule, scope, id, err)
	}
	return s.append(ctx, scope, record, func(held scopeRules) (bool, error) {
		if !held.ids[id] {
			return false, fmt.Errorf("%w: scope %q never held %q", ErrUnknownRule, scope, id)
		}
		return slices.ContainsFunc(held.inForce, func(r StoredRule) bool { return r.ID == id }), nil
	})
}

func (s StoredRules) require(method string) {
	switch {
	case s.Streams == nil:
		panic(fmt.Sprintf("policy: StoredRules.%s requires Streams", method))
	case len(s.Scopes) == 0:
		panic(fmt.Sprintf("policy: StoredRules.%s requires Scopes", method))
	}
}

func (s StoredRules) among(scope string) error {
	if !slices.Contains(s.Scopes, scope) {
		return fmt.Errorf("policy: scope %q is not one of the scopes %q", scope, s.Scopes)
	}
	return nil
}

func (s StoredRules) append(ctx context.Context, scope string, record store.Record, needed func(scopeRules) (bool, error)) error {
	if err := s.among(scope); err != nil {
		return err
	}
	for {
		held, err := s.read(ctx, scope)
		if err != nil {
			return err
		}
		if ok, err := needed(held); err != nil || !ok {
			return err
		}
		_, err = s.Streams.Append(ctx, scope, held.at, record)
		if err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrConflict) {
			return fmt.Errorf("policy: appending to scope %q: %w", scope, err)
		}
	}
}

func (s StoredRules) read(ctx context.Context, scope string) (scopeRules, error) {
	held := scopeRules{ids: map[string]bool{}}
	for stored, err := range s.Streams.Read(ctx, scope, 0) {
		if err != nil {
			return scopeRules{}, fmt.Errorf("policy: reading scope %q: %w", scope, err)
		}
		if err := held.apply(stored); err != nil {
			return scopeRules{}, fmt.Errorf("policy: reading scope %q: the record at position %d: %w", scope, stored.Position, err)
		}
	}
	return held, nil
}

package policy

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Rule sets the effect of a tool's calls: every call of Tool when Argument is empty, or the calls
// whose Argument is one of Values.
type Rule struct {
	// Tool names the tool the rule applies to.
	Tool string
	// Argument names the argument the rule matches; empty matches every call of the tool.
	Argument string
	// Values are the argument's values the rule matches, compared as Call.Value returns them.
	Values []string
	// Effect is the effect of a call the rule matches.
	Effect Effect
}

// Matches reports whether the rule applies to call.
func (r Rule) Matches(call Call) bool {
	if r.Tool != call.Tool {
		return false
	}
	if r.Argument == "" {
		return true
	}
	v, ok := call.Value(r.Argument)
	return ok && slices.Contains(r.Values, v)
}

// Rules is a rule set and a Policy: of the rules matching a call, a deny wins; otherwise the most
// specific rules decide, a rule on an argument and its values more specific than a rule on every
// call of its tool, an ask among them winning over an allow; and a call no rule matches takes its
// Default.
type Rules []Rule

// Decide returns the effect the rules give call. A rule whose Effect is not Allow, Deny, or Ask is
// an error.
func (rs Rules) Decide(_ context.Context, call Call) (Effect, error) {
	effect, err := rs.match(call)
	if err != nil {
		return "", err
	}
	if effect == "" {
		return Default(call), nil
	}
	return effect, nil
}

func (rs Rules) match(call Call) (Effect, error) {
	var decisive Rule
	for _, r := range rs {
		if err := r.validateEffect(); err != nil {
			return "", fmt.Errorf("policy: %w", err)
		}
		if r.Matches(call) && (decisive.Effect == "" || r.outranks(decisive)) {
			decisive = r
		}
	}
	return decisive.Effect, nil
}

func (r Rule) validateEffect() error {
	if !r.Effect.Valid() {
		return fmt.Errorf("rule on tool %s has effect %q, not allow, deny, or ask", r.Tool, r.Effect)
	}
	return nil
}

func (r Rule) validate() error {
	switch {
	case r.Tool == "":
		return errors.New("a rule names no tool")
	case r.Argument != "" && len(r.Values) == 0:
		return fmt.Errorf("rule on tool %s has argument %q and no values, so it matches no call", r.Tool, r.Argument)
	case r.Argument == "" && len(r.Values) > 0:
		return fmt.Errorf("rule on tool %s has values and no argument, so it would match every call", r.Tool)
	}
	return r.validateEffect()
}

func (r Rule) equal(other Rule) bool {
	return r.Tool == other.Tool && r.Argument == other.Argument && r.Effect == other.Effect &&
		slices.Equal(valueSet(r.Values), valueSet(other.Values))
}

func valueSet(values []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(values)))
}

func (r Rule) outranks(other Rule) bool {
	if r.Effect == Deny || other.Effect == Deny {
		return r.Effect == Deny
	}
	if keyed := r.Argument != ""; keyed != (other.Argument != "") {
		return keyed
	}
	return r.Effect == Ask
}

// Always returns the rule that approving call for good adds: an Allow on the call's value of its
// permission key, or on every call of the tool when it has no key. ok is false when the tool has a
// key and the call omits it, since no value then names what the call reaches. Among Rules, a
// matching deny, or a matching ask as specific as the rule, still wins over it. Among StoredRules,
// so does any matching ask in a scope nearer than the one it is added to.
func Always(call Call) (rule Rule, ok bool) {
	if call.Key == "" {
		return Rule{Tool: call.Tool, Effect: Allow}, true
	}
	value, ok := call.Value(call.Key)
	if !ok {
		return Rule{}, false
	}
	return Rule{Tool: call.Tool, Argument: call.Key, Values: []string{value}, Effect: Allow}, true
}

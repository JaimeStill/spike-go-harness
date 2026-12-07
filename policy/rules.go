package policy

import (
	"context"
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
	specific := -1
	var ask, allow bool
	for _, r := range rs {
		if !r.Effect.Valid() {
			return "", fmt.Errorf("policy: rule on tool %s has effect %q, not allow, deny, or ask", r.Tool, r.Effect)
		}
		if !r.Matches(call) {
			continue
		}
		if r.Effect == Deny {
			return Deny, nil
		}
		level := 0
		if r.Argument != "" {
			level = 1
		}
		if level < specific {
			continue
		}
		if level > specific {
			specific, ask, allow = level, false, false
		}
		switch r.Effect {
		case Ask:
			ask = true
		case Allow:
			allow = true
		}
	}
	switch {
	case ask:
		return Ask, nil
	case allow:
		return Allow, nil
	}
	return Default(call), nil
}

// Always returns the rule that approving call for good adds: an Allow on the call's value of its
// permission key, or on every call of the tool when it has no key. ok is false when the tool has a
// key and the call omits it, since no value then names what the call reaches. Among Rules, a
// matching deny, or a matching ask as specific as the rule, still wins over it.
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

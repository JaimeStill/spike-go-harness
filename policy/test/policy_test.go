package policy_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"testing"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func TestRulesDecide(t *testing.T) {
	allowed := tool.Facts{ReadOnly: true}
	asked := tool.Facts{}
	call := func(args string, facts tool.Facts) policy.Call {
		return policy.Call{Tool: "lookup", Key: "q", Arguments: jsontext.Value(args), Facts: facts}
	}
	on := func(effect policy.Effect, values ...string) policy.Rule {
		if len(values) == 0 {
			return policy.Rule{Tool: "lookup", Effect: effect}
		}
		return policy.Rule{Tool: "lookup", Argument: "q", Values: values, Effect: effect}
	}
	cases := map[string]struct {
		rules policy.Rules
		call  policy.Call
		want  policy.Effect
	}{
		"allow":                               {policy.Rules{on(policy.Allow)}, call(`{"q":"a"}`, asked), policy.Allow},
		"deny":                                {policy.Rules{on(policy.Deny)}, call(`{"q":"a"}`, allowed), policy.Deny},
		"ask":                                 {policy.Rules{on(policy.Ask)}, call(`{"q":"a"}`, allowed), policy.Ask},
		"no rule, no facts":                   {nil, call(`{"q":"a"}`, asked), policy.Ask},
		"no rule, read-only":                  {nil, call(`{"q":"a"}`, allowed), policy.Allow},
		"deny wins":                           {policy.Rules{on(policy.Allow), on(policy.Ask), on(policy.Deny, "a")}, call(`{"q":"a"}`, allowed), policy.Deny},
		"ask over allow":                      {policy.Rules{on(policy.Allow), on(policy.Ask)}, call(`{"q":"a"}`, allowed), policy.Ask},
		"ask over allow, both keyed":          {policy.Rules{on(policy.Allow, "a"), on(policy.Ask, "a", "b")}, call(`{"q":"a"}`, allowed), policy.Ask},
		"keyed allow over whole-tool ask":     {policy.Rules{on(policy.Ask), on(policy.Allow, "a")}, call(`{"q":"a"}`, asked), policy.Allow},
		"keyed ask over whole-tool allow":     {policy.Rules{on(policy.Ask, "a"), on(policy.Allow)}, call(`{"q":"a"}`, allowed), policy.Ask},
		"whole-tool deny over keyed allow":    {policy.Rules{on(policy.Allow, "a"), on(policy.Deny)}, call(`{"q":"a"}`, allowed), policy.Deny},
		"a missed keyed allow leaves the ask": {policy.Rules{on(policy.Ask), on(policy.Allow, "b")}, call(`{"q":"a"}`, allowed), policy.Ask},
		"value misses":                        {policy.Rules{on(policy.Deny, "b", "c")}, call(`{"q":"a"}`, allowed), policy.Allow},
		"argument absent":                     {policy.Rules{on(policy.Deny, "a")}, call(`{}`, allowed), policy.Allow},
		"other tool":                          {policy.Rules{{Tool: "fetch", Effect: policy.Deny}}, call(`{"q":"a"}`, allowed), policy.Allow},
		"number value":                        {policy.Rules{{Tool: "lookup", Argument: "n", Values: []string{"7"}, Effect: policy.Deny}}, call(`{"n": 7}`, allowed), policy.Deny},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := decide(t, c.rules, c.call); got != c.want {
				t.Errorf("effect = %q, want %q", got, c.want)
			}
		})
	}
}

func TestRulesWithAnUnknownEffectErr(t *testing.T) {
	unknown := policy.Rule{Tool: "fetch", Effect: "maybe"}
	deny := policy.Rule{Tool: "lookup", Effect: policy.Deny}
	for name, rules := range map[string]policy.Rules{
		"alone":         {unknown},
		"before a deny": {unknown, deny},
		"after a deny":  {deny, unknown},
	} {
		t.Run(name, func(t *testing.T) {
			if effect, err := rules.Decide(t.Context(), policy.Call{Tool: "lookup"}); err == nil {
				t.Errorf("effect = %q, want an error", effect)
			}
		})
	}
}

func TestDefaultFromFacts(t *testing.T) {
	cases := map[string]struct {
		facts, hints tool.Facts
		want         policy.Effect
	}{
		"nothing declared":              {want: policy.Ask},
		"read-only":                     {facts: tool.Facts{ReadOnly: true}, want: policy.Allow},
		"scratch-only":                  {facts: tool.Facts{ScratchOnly: true}, want: policy.Allow},
		"destructive":                   {facts: tool.Facts{Destructive: true}, want: policy.Ask},
		"replay-safe":                   {facts: tool.Facts{ReplaySafe: true}, want: policy.Ask},
		"read-only and destructive":     {facts: tool.Facts{ReadOnly: true, Destructive: true}, want: policy.Ask},
		"destructive and scratch-only":  {facts: tool.Facts{Destructive: true, ScratchOnly: true}, want: policy.Allow},
		"contradictory in scratch":      {facts: tool.Facts{ReadOnly: true, Destructive: true, ScratchOnly: true}, want: policy.Ask},
		"hinted read-only":              {hints: tool.Facts{ReadOnly: true}, want: policy.Ask},
		"hinted scratch-only":           {hints: tool.Facts{ScratchOnly: true}, want: policy.Ask},
		"hinted read-only, replay-safe": {facts: tool.Facts{ReplaySafe: true}, hints: tool.Facts{ReadOnly: true}, want: policy.Ask},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			call := policy.Call{Tool: "fetch", Arguments: jsontext.Value(`{}`), Facts: c.facts, Hints: c.hints}
			if got := policy.Default(call); got != c.want {
				t.Errorf("Default = %q, want %q", got, c.want)
			}
		})
	}
}

func TestAlwaysAllowsTheCallsItsRuleNames(t *testing.T) {
	call := func(key, args string) policy.Call {
		return policy.Call{Tool: "edit", Key: key, Arguments: jsontext.Value(args)}
	}
	cases := map[string]struct {
		approved, next policy.Call
		rule           policy.Rule
		want           policy.Effect
	}{
		"the same key value": {
			approved: call("target", `{"target":"a","text":"one"}`),
			next:     call("target", `{"target":"a","text":"two"}`),
			rule:     policy.Rule{Tool: "edit", Argument: "target", Values: []string{"a"}, Effect: policy.Allow},
			want:     policy.Allow,
		},
		"another key value": {
			approved: call("target", `{"target":"a"}`),
			next:     call("target", `{"target":"b"}`),
			rule:     policy.Rule{Tool: "edit", Argument: "target", Values: []string{"a"}, Effect: policy.Allow},
			want:     policy.Ask,
		},
		"a key value that is no string": {
			approved: call("target", `{"target": {"id": 7}}`),
			next:     call("target", `{"target":{"id":7}}`),
			rule:     policy.Rule{Tool: "edit", Argument: "target", Values: []string{`{"id":7}`}, Effect: policy.Allow},
			want:     policy.Allow,
		},
		"no key": {
			approved: call("", `{"target":"a"}`),
			next:     call("", `{"target":"b"}`),
			rule:     policy.Rule{Tool: "edit", Effect: policy.Allow},
			want:     policy.Allow,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			rule, ok := policy.Always(c.approved)
			if !ok {
				t.Fatal("Always gave no rule")
			}
			if !reflect.DeepEqual(rule, c.rule) {
				t.Errorf("rule = %+v, want %+v", rule, c.rule)
			}
			if got := decide(t, policy.Rules{}, c.approved); got != policy.Ask {
				t.Errorf("without the rule, the approved call's effect = %q, want ask", got)
			}
			if got := decide(t, policy.Rules{rule}, c.approved); got != policy.Allow {
				t.Errorf("the approved call's effect = %q, want allow", got)
			}
			if got := decide(t, policy.Rules{rule}, c.next); got != c.want {
				t.Errorf("the next call's effect = %q, want %q", got, c.want)
			}
			deny := policy.Rule{Tool: "edit", Effect: policy.Deny}
			if got := decide(t, policy.Rules{rule, deny}, c.approved); got != policy.Deny {
				t.Errorf("with a matching deny, the approved call's effect = %q, want deny", got)
			}
		})
	}
}

func TestAlwaysGivesNoRuleWhenTheCallOmitsItsKey(t *testing.T) {
	call := policy.Call{Tool: "edit", Key: "target", Arguments: jsontext.Value(`{"text":"one"}`)}
	if rule, ok := policy.Always(call); ok {
		t.Errorf("Always = %+v, want no rule", rule)
	}
}

func TestFuncDecides(t *testing.T) {
	failed := errors.New("no decision")
	var p policy.Policy = policy.Func(func(_ context.Context, call policy.Call) (policy.Effect, error) {
		if call.Tool == "edit" {
			return policy.Deny, nil
		}
		return "", failed
	})
	if got := decide(t, p, policy.Call{Tool: "edit"}); got != policy.Deny {
		t.Errorf("effect = %q, want deny", got)
	}
	if _, err := p.Decide(t.Context(), policy.Call{Tool: "fetch"}); !errors.Is(err, failed) {
		t.Errorf("err = %v, want %v", err, failed)
	}
}

func decide(t *testing.T, p policy.Policy, call policy.Call) policy.Effect {
	t.Helper()
	effect, err := p.Decide(t.Context(), call)
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	return effect
}

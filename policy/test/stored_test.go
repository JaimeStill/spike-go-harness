package policy_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	near = "rules/session"
	mid  = "rules/project"
	far  = "rules/user"
)

func TestStoredRulesDecideAcrossScopes(t *testing.T) {
	readOnly := tool.Facts{ReadOnly: true}
	cases := map[string]struct {
		near, mid, far policy.Rules
		facts          tool.Facts
		want           policy.Effect
	}{
		"no rules, no facts":                        {want: policy.Ask},
		"no rules, read-only":                       {facts: readOnly, want: policy.Allow},
		"no matching rule, read-only":               {near: policy.Rules{keyed(policy.Deny, "b")}, far: policy.Rules{{Tool: "fetch", Effect: policy.Deny}}, facts: readOnly, want: policy.Allow},
		"far whole-tool deny over near keyed allow": {near: policy.Rules{keyed(policy.Allow, "a")}, far: policy.Rules{whole(policy.Deny)}, want: policy.Deny},
		"far keyed deny over nearer rules":          {near: policy.Rules{whole(policy.Ask)}, mid: policy.Rules{keyed(policy.Allow, "a")}, far: policy.Rules{keyed(policy.Deny, "a")}, want: policy.Deny},
		"near deny over far keyed allow":            {near: policy.Rules{whole(policy.Deny)}, mid: policy.Rules{keyed(policy.Allow, "a")}, far: policy.Rules{keyed(policy.Ask, "a")}, want: policy.Deny},
		"near whole-tool allow over far keyed ask":  {near: policy.Rules{whole(policy.Allow)}, far: policy.Rules{keyed(policy.Ask, "a")}, want: policy.Allow},
		"near whole-tool ask over far keyed allow":  {near: policy.Rules{whole(policy.Ask)}, far: policy.Rules{keyed(policy.Allow, "a")}, facts: readOnly, want: policy.Ask},
		"a near miss leaves the next scope":         {near: policy.Rules{keyed(policy.Ask, "b")}, mid: policy.Rules{whole(policy.Allow)}, far: policy.Rules{whole(policy.Ask)}, want: policy.Allow},
		"keyed over whole-tool in the near scope":   {near: policy.Rules{whole(policy.Ask), keyed(policy.Allow, "a")}, far: policy.Rules{whole(policy.Ask)}, want: policy.Allow},
		"ask over allow in the near scope":          {near: policy.Rules{whole(policy.Allow), whole(policy.Ask)}, far: policy.Rules{whole(policy.Allow)}, facts: readOnly, want: policy.Ask},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, mid, far}}
			for scope, rules := range map[string]policy.Rules{near: c.near, mid: c.mid, far: c.far} {
				for _, r := range rules {
					add(t, s, scope, r)
				}
			}
			call := lookup("a")
			call.Facts = c.facts
			if got := decide(t, s, call); got != c.want {
				t.Errorf("effect = %q, want %q", got, c.want)
			}
		})
	}
}

func TestStoredRulesRepeatedScopeCountsAtItsNearestPlace(t *testing.T) {
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, far, near}}
	add(t, s, near, whole(policy.Allow))
	add(t, s, far, whole(policy.Ask))
	if got := decide(t, s, lookup("a")); got != policy.Allow {
		t.Errorf("effect = %q, want allow", got)
	}
}

func TestStoredRulesReadsHandWrittenRecords(t *testing.T) {
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near}}
	write(t, s.Streams, near,
		record("policy/rule", 1, `{"effect": "deny", "tool": "lookup", "id": "r1"}`),
		record("policy/rule", 1, `{"id":"r2","tool":"lookup","argument":"q","values":["a","b"],"effect":"allow"}`),
		record("policy/revocation", 1, `{"rule":"r1"}`),
	)
	want := []policy.StoredRule{{ID: "r2", Rule: keyed(policy.Allow, "a", "b")}}
	if got := inForce(t, s, near); !reflect.DeepEqual(got, want) {
		t.Errorf("in force = %+v, want %+v", got, want)
	}
	if got := decide(t, s, lookup("b")); got != policy.Allow {
		t.Errorf("effect = %q, want allow", got)
	}
}

func TestStoredRulesUnreadableRecordIsAnErrorWhateverElseMatches(t *testing.T) {
	const good = `{"id":"r1","tool":"fetch","effect":"allow"}`
	cases := map[string]struct {
		record store.Record
		reason string
	}{
		"an unknown kind":               {record("policy/budget", 1, good), `unknown kind "policy/budget"`},
		"a kind with no layer":          {record("rule", 1, good), `unknown kind "rule"`},
		"a newer rule":                  {record("policy/rule", 2, good), "version 2"},
		"a newer revocation":            {record("policy/revocation", 2, `{"rule":"r0"}`), "version 2"},
		"an unknown member of a rule":   {record("policy/rule", 1, `{"id":"r1","tool":"fetch","effect":"allow","until":"noon"}`), "until"},
		"an unknown member, revocation": {record("policy/revocation", 1, `{"rule":"r0","until":"noon"}`), "until"},
		"a member in another case":      {record("policy/rule", 1, `{"id":"r1","tool":"fetch","effect":"allow","Values":["a"]}`), "Values"},
		"a null rule":                   {record("policy/rule", 1, `null`), "no id"},
		"a rule that is no object":      {record("policy/rule", 1, `"r1"`), "policy/rule"},
		"a rule with no tool":           {record("policy/rule", 1, `{"id":"r1","effect":"allow"}`), "no tool"},
		"an unknown effect":             {record("policy/rule", 1, `{"id":"r1","tool":"fetch","effect":"maybe"}`), "maybe"},
		"values with no argument":       {record("policy/rule", 1, `{"id":"r1","tool":"fetch","values":["a"],"effect":"allow"}`), "no argument"},
		"an argument with no values":    {record("policy/rule", 1, `{"id":"r1","tool":"fetch","argument":"q","effect":"deny"}`), "no values"},
		"a repeated id":                 {record("policy/rule", 1, `{"id":"r0","tool":"fetch","effect":"allow"}`), "second rule"},
		"a revocation of no rule":       {record("policy/revocation", 1, `{"rule":"r9"}`), "r9"},
	}
	for name, c := range cases {
		for _, effect := range []policy.Effect{policy.Allow, policy.Deny} {
			for _, place := range []string{near, far} {
				t.Run(fmt.Sprintf("%s, %s beside it, in %s", name, effect, place), func(t *testing.T) {
					s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, mid, far}}
					add(t, s, mid, whole(effect))
					write(t, s.Streams, place, record("policy/rule", 1, fmt.Sprintf(`{"id":"r0","tool":"lookup","effect":%q}`, effect)))
					if got := decide(t, s, lookup("a")); got != effect {
						t.Fatalf("before the record, effect = %q, want %q", got, effect)
					}
					if _, err := s.Streams.Append(t.Context(), place, 1, c.record); err != nil {
						t.Fatal(err)
					}
					got, err := s.Decide(t.Context(), lookup("a"))
					refused(t, "Decide", err, place, "position 2", c.reason)
					if got != "" {
						t.Errorf("effect = %q beside the error, want none", got)
					}
					_, err = s.InForce(t.Context(), place)
					refused(t, "InForce", err, c.reason)
					_, err = s.Add(t.Context(), place, whole(policy.Ask))
					refused(t, "Add", err, c.reason)
					refused(t, "Revoke", s.Revoke(t.Context(), place, "r0"), c.reason)
					if n := len(records(t, s.Streams, place)); n != 2 {
						t.Errorf("the scope has %d records, want 2", n)
					}
				})
			}
		}
	}
}

func TestStoredRulesAddAndRevokeEachAppendARecord(t *testing.T) {
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, far}}
	deny := add(t, s, near, whole(policy.Deny))
	allow := add(t, s, near, keyed(policy.Allow, "a"))
	added := records(t, s.Streams, near)
	want := []policy.StoredRule{{ID: deny, Rule: whole(policy.Deny)}, {ID: allow, Rule: keyed(policy.Allow, "a")}}
	if got := inForce(t, s, near); !reflect.DeepEqual(got, want) {
		t.Errorf("in force = %+v, want %+v", got, want)
	}
	if got := decide(t, s, lookup("a")); got != policy.Deny {
		t.Errorf("effect = %q, want deny", got)
	}

	revoke(t, s, near, deny)
	if got := inForce(t, s, near); !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("after the revoke, in force = %+v, want %+v", got, want[1:])
	}
	if got := decide(t, s, lookup("a")); got != policy.Allow {
		t.Errorf("after the revoke, effect = %q, want allow", got)
	}
	all := records(t, s.Streams, near)
	if len(added) != 2 || len(all) != 3 || !reflect.DeepEqual(all[:2], added) {
		t.Errorf("records = %v after the adds and %v after the revoke, want 2, then one more", added, all)
	}
	if got := inForce(t, s, far); len(got) != 0 {
		t.Errorf("the other scope has %+v in force, want nothing", got)
	}
}

func TestStoredRulesAddOfAnEqualRuleStoresNothing(t *testing.T) {
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, far}}
	first := add(t, s, near, keyed(policy.Allow, "a", "b"))
	if again := add(t, s, near, keyed(policy.Allow, "b", "a", "b")); again != first {
		t.Errorf("the equal rule's id = %q, want %q", again, first)
	}
	if n := len(records(t, s.Streams, near)); n != 1 {
		t.Fatalf("the scope has %d records, want 1", n)
	}
	ids := []string{
		first,
		add(t, s, near, keyed(policy.Allow, "a")),
		add(t, s, near, keyed(policy.Ask, "a", "b")),
		add(t, s, near, whole(policy.Allow)),
		add(t, s, near, policy.Rule{Tool: "fetch", Argument: "q", Values: []string{"a", "b"}, Effect: policy.Allow}),
		add(t, s, near, policy.Rule{Tool: "lookup", Argument: "n", Values: []string{"a", "b"}, Effect: policy.Allow}),
		add(t, s, far, keyed(policy.Allow, "a", "b")),
	}
	revoke(t, s, near, first)
	ids = append(ids, add(t, s, near, keyed(policy.Allow, "a", "b")))
	slices.Sort(ids)
	if distinct := slices.Compact(slices.Clone(ids)); len(distinct) != len(ids) {
		t.Errorf("ids = %q, want each rule to have its own, the one added after its revoke included", ids)
	}
}

func TestStoredRulesRevokeOfARuleNotInForce(t *testing.T) {
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, far}}
	id := add(t, s, near, whole(policy.Allow))
	for name, c := range map[string]struct{ scope, id string }{
		"an id no scope holds": {near, "r9"},
		"no id":                {near, ""},
		"invalid UTF-8":        {near, "\xff"},
		"another scope's id":   {far, id},
	} {
		t.Run(name, func(t *testing.T) {
			if err := s.Revoke(t.Context(), c.scope, c.id); !errors.Is(err, policy.ErrUnknownRule) {
				t.Errorf("err = %v, want ErrUnknownRule", err)
			}
		})
	}
	if got := inForce(t, s, near); len(got) != 1 {
		t.Fatalf("in force = %+v, want the one rule", got)
	}
	revoke(t, s, near, id)
	revoke(t, s, near, id)
	if n := len(records(t, s.Streams, near)); n != 2 {
		t.Errorf("the scope has %d records, want 2: revoking again stores nothing", n)
	}
}

func TestStoredRulesAddRefusesARuleThatCouldNeverBeValid(t *testing.T) {
	for name, rule := range map[string]policy.Rule{
		"no tool":                    {Effect: policy.Deny},
		"no effect":                  {Tool: "lookup"},
		"an unknown effect":          {Tool: "lookup", Effect: "maybe"},
		"an argument with no values": {Tool: "lookup", Argument: "q", Effect: policy.Deny},
		"values with no argument":    {Tool: "lookup", Values: []string{"a"}, Effect: policy.Allow},
		"invalid UTF-8":              keyed(policy.Deny, "\xff"),
	} {
		t.Run(name, func(t *testing.T) {
			s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near}}
			if id, err := s.Add(t.Context(), near, rule); err == nil {
				t.Errorf("Add = %q, want an error", id)
			}
			if got := records(t, s.Streams, near); len(got) != 0 {
				t.Errorf("records = %v, want none", got)
			}
		})
	}
}

func TestStoredRulesRefusesAScopeItDoesNotRead(t *testing.T) {
	streams := &memory.Streams{}
	s := policy.StoredRules{Streams: streams, Scopes: []string{near}}
	other := policy.StoredRules{Streams: streams, Scopes: []string{far}}
	id := add(t, other, far, whole(policy.Deny))
	_, err := s.Add(t.Context(), far, whole(policy.Allow))
	refused(t, "Add", err, far)
	_, err = s.InForce(t.Context(), far)
	refused(t, "InForce", err, far)
	refused(t, "Revoke", s.Revoke(t.Context(), far, id), far)
	if n := len(records(t, streams, far)); n != 1 {
		t.Errorf("the scope has %d records, want 1", n)
	}
}

func TestStoredRulesPanicsWithoutARequiredField(t *testing.T) {
	methods := map[string]func(policy.StoredRules){
		"Decide":  func(s policy.StoredRules) { _, _ = s.Decide(t.Context(), lookup("a")) },
		"InForce": func(s policy.StoredRules) { _, _ = s.InForce(t.Context(), near) },
		"Add":     func(s policy.StoredRules) { _, _ = s.Add(t.Context(), near, whole(policy.Allow)) },
		"Revoke":  func(s policy.StoredRules) { _ = s.Revoke(t.Context(), near, "r1") },
	}
	for field, s := range map[string]policy.StoredRules{
		"Streams": {Scopes: []string{near}},
		"Scopes":  {Streams: &memory.Streams{}},
	} {
		for method, call := range methods {
			t.Run(method+" without "+field, func(t *testing.T) {
				want := "policy: StoredRules." + method + " requires " + field
				defer func() {
					if got := recover(); got != want {
						t.Errorf("panic = %v, want %q", got, want)
					}
				}()
				call(s)
			})
		}
	}
}

func TestStoredRulesRetriesAfterAnotherAppend(t *testing.T) {
	setup := func(t *testing.T) (direct policy.StoredRules, contended policy.StoredRules, before *func()) {
		streams := &memory.Streams{}
		before = new(func())
		scopes := []string{near}
		return policy.StoredRules{Streams: streams, Scopes: scopes},
			policy.StoredRules{Streams: interrupted{streams, before}, Scopes: scopes}, before
	}
	t.Run("an add keeps both rules", func(t *testing.T) {
		direct, contended, before := setup(t)
		*before = func() { add(t, direct, near, whole(policy.Deny)) }
		add(t, contended, near, whole(policy.Allow))
		if got := inForce(t, direct, near); len(got) != 2 || got[0].Effect != policy.Deny || got[1].Effect != policy.Allow {
			t.Errorf("in force = %+v, want the deny, then the allow", got)
		}
	})
	t.Run("an add finds the equal rule added first", func(t *testing.T) {
		direct, contended, before := setup(t)
		var first string
		*before = func() { first = add(t, direct, near, whole(policy.Allow)) }
		if id := add(t, contended, near, whole(policy.Allow)); id != first || first == "" {
			t.Errorf("id = %q, want the first rule's, %q", id, first)
		}
		if n := len(records(t, direct.Streams, near)); n != 1 {
			t.Errorf("the scope has %d records, want 1", n)
		}
	})
	t.Run("a revoke finds the rule revoked first", func(t *testing.T) {
		direct, contended, before := setup(t)
		id := add(t, direct, near, whole(policy.Allow))
		*before = func() { revoke(t, direct, near, id) }
		revoke(t, contended, near, id)
		if n := len(records(t, direct.Streams, near)); n != 2 {
			t.Errorf("the scope has %d records, want 2", n)
		}
	})
}

func TestStoredRulesRetriesEndWithTheContext(t *testing.T) {
	for _, method := range []string{"Add", "Revoke"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			attempts := 0
			s := policy.StoredRules{Scopes: []string{near}, Streams: conflicting{&memory.Streams{}, func() {
				if attempts++; attempts == 3 {
					cancel()
				}
			}}}
			write(t, s.Streams.(conflicting).Streams, near, record("policy/rule", 1, `{"id":"r1","tool":"fetch","effect":"allow"}`))
			var err error
			if method == "Add" {
				_, err = s.Add(ctx, near, whole(policy.Allow))
			} else {
				err = s.Revoke(ctx, near, "r1")
			}
			if !errors.Is(err, context.Canceled) || attempts != 3 {
				t.Errorf("err = %v after %d attempts, want the context's after 3", err, attempts)
			}
		})
	}
}

func TestStoredRulesReturnsTheStoresError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near}}
	if effect, err := s.Decide(ctx, lookup("a")); !errors.Is(err, context.Canceled) || effect != "" {
		t.Errorf("Decide = %q, %v, want the context's error", effect, err)
	}
	s.Scopes = []string{near, "Not A Name"}
	add(t, s, near, whole(policy.Deny))
	if effect, err := s.Decide(t.Context(), lookup("a")); !errors.Is(err, store.ErrInvalidName) || effect != "" {
		t.Errorf("Decide = %q, %v, want ErrInvalidName", effect, err)
	}
}

func TestStoredRulesConcurrentAddsAllStay(t *testing.T) {
	s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near}}
	const writers = 16
	var group sync.WaitGroup
	for i := range writers {
		group.Go(func() {
			if _, err := s.Add(t.Context(), near, keyed(policy.Allow, fmt.Sprint(i))); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if got := inForce(t, s, near); len(got) != writers {
		t.Errorf("%d rules are in force, want %d", len(got), writers)
	}
}

func TestStoredRulesAlwaysRuleAllowsTheCallFromThenOn(t *testing.T) {
	for name, call := range map[string]policy.Call{
		"a key":                         lookup("a   <b> \x00 é"),
		"a key value that is no string": {Tool: "lookup", Key: "q", Arguments: jsontext.Value(`{"q": {"id": 7.0, "n": "é"}}`)},
		"no key":                        {Tool: "lookup", Arguments: jsontext.Value(`{"q":"a"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			s := policy.StoredRules{Streams: &memory.Streams{}, Scopes: []string{near, far}}
			add(t, s, far, whole(policy.Ask))
			if got := decide(t, s, call); got != policy.Ask {
				t.Fatalf("effect = %q, want ask", got)
			}
			rule, ok := policy.Always(call)
			if !ok {
				t.Fatal("Always gave no rule")
			}
			add(t, s, near, rule)
			if got := decide(t, s, call); got != policy.Allow {
				t.Errorf("with the rule, effect = %q, want allow", got)
			}
			add(t, s, far, whole(policy.Deny))
			if got := decide(t, s, call); got != policy.Deny {
				t.Errorf("with a farther deny, effect = %q, want deny", got)
			}
		})
	}
}

type interrupted struct {
	store.Streams
	before *func()
}

func (s interrupted) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	if before := *s.before; before != nil {
		*s.before = nil
		before()
	}
	return s.Streams.Append(ctx, stream, at, records...)
}

type conflicting struct {
	store.Streams
	attempt func()
}

func (s conflicting) Append(context.Context, string, store.Position, ...store.Record) (store.Position, error) {
	s.attempt()
	return 0, store.ErrConflict
}

func lookup(q string) policy.Call {
	args, err := jsontext.AppendQuote([]byte(`{"q":`), q)
	if err != nil {
		panic(err)
	}
	return policy.Call{Tool: "lookup", Key: "q", Arguments: append(args, '}')}
}

func whole(effect policy.Effect) policy.Rule {
	return policy.Rule{Tool: "lookup", Effect: effect}
}

func keyed(effect policy.Effect, values ...string) policy.Rule {
	return policy.Rule{Tool: "lookup", Argument: "q", Values: values, Effect: effect}
}

func record(kind string, version int, payload string) store.Record {
	return store.Record{Kind: kind, Version: version, Payload: jsontext.Value(payload)}
}

func write(t *testing.T, streams store.Streams, scope string, records ...store.Record) {
	t.Helper()
	if _, err := streams.Append(t.Context(), scope, 0, records...); err != nil {
		t.Fatalf("Append: %v", err)
	}
}

func records(t *testing.T, streams store.Streams, scope string) []store.Stored {
	t.Helper()
	var all []store.Stored
	for r, err := range streams.Read(t.Context(), scope, 0) {
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		all = append(all, r)
	}
	return all
}

func add(t *testing.T, s policy.StoredRules, scope string, rule policy.Rule) string {
	t.Helper()
	id, err := s.Add(t.Context(), scope, rule)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return id
}

func revoke(t *testing.T, s policy.StoredRules, scope, id string) {
	t.Helper()
	if err := s.Revoke(t.Context(), scope, id); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
}

func inForce(t *testing.T, s policy.StoredRules, scope string) []policy.StoredRule {
	t.Helper()
	rules, err := s.InForce(t.Context(), scope)
	if err != nil {
		t.Fatalf("InForce: %v", err)
	}
	return rules
}

func refused(t *testing.T, method string, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s succeeded, want an error", method)
		return
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%s: %v, want it to name %q", method, err, part)
		}
	}
}

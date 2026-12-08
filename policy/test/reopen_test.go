//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package policy_test

import (
	"reflect"
	"testing"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

func TestStoredRulesOutliveTheStoreThatWroteThem(t *testing.T) {
	dir := t.TempDir()
	reopened := func(use func(policy.StoredRules)) {
		t.Helper()
		s, err := jsonl.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		use(policy.StoredRules{Streams: s.Streams(), Scopes: []string{near, far}})
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	call := lookup("a   <b> \x00 é")
	always, ok := policy.Always(call)
	if !ok {
		t.Fatal("Always gave no rule")
	}
	var allow, deny string
	reopened(func(s policy.StoredRules) {
		if got := decide(t, s, call); got != policy.Ask {
			t.Errorf("with no rules, effect = %q, want ask", got)
		}
		allow = add(t, s, near, always)
		deny = add(t, s, far, whole(policy.Deny))
	})
	reopened(func(s policy.StoredRules) {
		if got := decide(t, s, call); got != policy.Deny {
			t.Errorf("effect = %q, want deny", got)
		}
		listed := inForce(t, s, far)
		if len(listed) != 1 || listed[0].ID != deny {
			t.Fatalf("in force = %+v, want the deny, %q", listed, deny)
		}
		revoke(t, s, far, listed[0].ID)
	})
	reopened(func(s policy.StoredRules) {
		if got := decide(t, s, call); got != policy.Allow {
			t.Errorf("after the revoke, effect = %q, want allow", got)
		}
		if got, want := inForce(t, s, near), []policy.StoredRule{{ID: allow, Rule: always}}; !reflect.DeepEqual(got, want) {
			t.Errorf("in force = %+v, want %+v", got, want)
		}
		write(t, s.Streams, "rules/newer", record("policy/rule", 2, `{"id":"r1","tool":"fetch","effect":"allow"}`))
	})
	reopened(func(s policy.StoredRules) {
		s.Scopes = append(s.Scopes, "rules/newer")
		_, err := s.Decide(t.Context(), call)
		refused(t, "Decide", err, "rules/newer", "version 2")
	})
}

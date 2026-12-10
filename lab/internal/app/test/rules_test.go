package app_test

import (
	"bytes"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/policy"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

const unknownID = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"

func lists(t *testing.T) func(aitest.ChatRequest) aitest.Reply {
	return func(req aitest.ChatRequest) aitest.Reply {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case last.Role == "user" && last.Text == "List here":
			return calling(t, fcall{"fs_list", `{"path":"."}`})
		case last.Role == "user" && last.Text == "List notes":
			return calling(t, fcall{"fs_list", `{"path":"notes"}`})
		case last.Role == "user" && last.Text == "List it":
			return calling(t, fcall{"fs_list", `{}`})
		case last.Role == "tool" && len(toolText(req)) == 1 && lastUser(req) == "List it":
			return calling(t, fcall{"fs_list", `{"path":"notes"}`})
		}
		return aitest.ChatReply{Text: "Done."}
	}
}

func rulesOf(t *testing.T, addr, id string) []chat.SessionRule {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id+"/rules", nil)
	if code != http.StatusOK {
		t.Fatalf("GET rules = %d %s, want 200", code, body)
	}
	return decode[chat.RuleList](t, body).Rules
}

func revoke(t *testing.T, addr, id, rule string) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodDelete, addr, "/api/sessions/"+id+"/rules/"+rule, nil)
}

func approvedForGood(t *testing.T, s *stream, addr, id, text string) {
	t.Helper()
	post(t, addr, id, chat.Message{Text: text})
	got := s.until(t, "the answer to "+text+" to wait", settled(t, id, chat.Waiting))
	p := stateOf(t, got[len(got)-1]).Pending
	if len(p) != 1 {
		t.Fatalf("pending = %+v, want one call", p)
	}
	if code, body := decide(t, addr, id, chat.Decision{Entry: p[0].Entry, Approve: true, Always: true}); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
	s.until(t, "the answer to "+text+" to end", settled(t, id, chat.Done))
}

type listedRule struct {
	tool   string
	effect policy.Effect
	values string
	text   string
}

func shownRules(rs []chat.SessionRule) []listedRule {
	var out []listedRule
	for _, r := range rs {
		out = append(out, listedRule{r.Tool, r.Effect, "[" + strings.Join(r.Values, " ") + "]", r.Text})
	}
	return out
}

func TestRules_ListsTheSessionsOwnRulesInTheOrderTheyWereAdded(t *testing.T) {
	cfg := model(t, lists(t))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Effect: policy.Ask})
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_delete", Effect: policy.Deny})
	id := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Deny})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	s := follow(t, addr, "")
	approvedForGood(t, s, addr, id, "List notes")
	approvedForGood(t, s, addr, id, "List here")

	rs := rulesOf(t, addr, id)
	want := []listedRule{
		{"fs_write", policy.Deny, "[]", "fs_write: every call"},
		{"fs_list", policy.Allow, "[notes]", "fs_list: notes"},
		{"fs_list", policy.Allow, "[.]", "fs_list: ."},
	}
	if got := shownRules(rs); !slices.Equal(got, want) {
		t.Errorf("the session's rules = %+v, want %+v, and never the lab's", got, want)
	}
	for _, r := range rs {
		if r.ID == "" || r.Values == nil {
			t.Errorf("the rule %+v, want an id and its values never null", r)
		}
	}
	if got := sessionRules(t, cfg.Data.Dir, id); len(got) != len(rs) || got[1].ID != rs[1].ID {
		t.Errorf("the stored rules = %+v, want the listed ones %+v", got, rs)
	}
}

func TestRules_ASessionWithNoRulesListsAnEmptyArray(t *testing.T) {
	cfg := model(t, lists(t))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Effect: policy.Ask})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	id := createSession(t, addr).ID

	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id+"/rules", nil)
	if code != http.StatusOK || !bytes.Equal(bytes.TrimSpace(body), []byte(`{"rules":[]}`)) {
		t.Errorf("GET rules of a session with none = %d %s, want 200 {\"rules\":[]}", code, body)
	}
}

func TestRules_ARevokedRuleAsksAgainOnTheNextCall(t *testing.T) {
	cfg := model(t, lists(t))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Effect: policy.Ask})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	id := createSession(t, addr).ID
	s := follow(t, addr, "")
	approvedForGood(t, s, addr, id, "List here")
	answered(t, s, addr, id, "List here")
	rs := rulesOf(t, addr, id)
	if len(rs) != 1 {
		t.Fatalf("the session's rules = %+v, want the one Always added", rs)
	}

	cursor := readThread(t, addr, id).Cursor
	after := follow(t, addr, cursor)
	if code, body := revoke(t, addr, id, rs[0].ID); code != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("DELETE the rule = %d %s, want 204 with no body", code, body)
	}
	got := after.until(t, "the revocation's update", func(d delivered) bool {
		return d.event.Type == chat.TypeUpdated && d.event.Subject == id
	})
	if sum := stateOf(t, got[len(got)-1]); sum.ID != id {
		t.Errorf("the revocation's update = %+v, want the session %q", sum, id)
	}
	if got := rulesOf(t, addr, id); len(got) != 0 {
		t.Errorf("the session's rules after the revocation = %+v, want none", got)
	}

	post(t, addr, id, chat.Message{Text: "List here"})
	got = s.until(t, "the answer to wait", settled(t, id, chat.Waiting))
	if p := stateOf(t, got[len(got)-1]).Pending; len(p) != 1 || p[0].Tool != "fs_list" {
		t.Errorf("pending after the revocation = %+v, want the listing the rule allowed", p)
	}
}

func TestRules_ARevocationWhileTheAnswerWaits(t *testing.T) {
	cfg := model(t, lists(t))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Effect: policy.Ask})
	id := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Argument: "path", Values: []string{"notes"}, Effect: policy.Allow})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	s := follow(t, addr, "")
	post(t, addr, id, chat.Message{Text: "List it"})
	got := s.until(t, "the answer to wait", settled(t, id, chat.Waiting))
	p := stateOf(t, got[len(got)-1]).Pending
	if len(p) != 1 {
		t.Fatalf("pending = %+v, want the listing with no path", p)
	}
	rs := rulesOf(t, addr, id)
	if len(rs) != 1 || rs[0].Text != "fs_list: notes" {
		t.Fatalf("the session's rules = %+v, want the seeded one", rs)
	}

	if code, body := revoke(t, addr, id, rs[0].ID); code != http.StatusNoContent {
		t.Fatalf("DELETE the rule while the answer waits = %d %s, want 204", code, body)
	}
	if got := readThread(t, addr, id).Session; got.State != chat.Waiting || len(got.Pending) != 1 {
		t.Errorf("the session after the revocation = %+v, want it still waiting on its call", got)
	}
	if code, body := decide(t, addr, id, chat.Decision{Entry: p[0].Entry, Approve: true}); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
	got = s.until(t, "the answer to wait again", func(d delivered) bool {
		sum := stateOf(t, d)
		return d.event.Subject == id && sum.ID == id && sum.State == chat.Waiting && len(sum.Pending) == 1 && sum.Pending[0].Entry != p[0].Entry
	})
	if next := stateOf(t, got[len(got)-1]).Pending[0]; next.Arguments != `{"path":"notes"}` {
		t.Errorf("the next pending call = %+v, want the listing of notes the revoked rule allowed", next)
	}
}

func TestRules_RefusesAnUnknownSessionOrRule(t *testing.T) {
	cfg := model(t, lists(t))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Effect: policy.Ask})
	id := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Deny})
	other := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_delete", Effect: policy.Deny})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	rule := rulesOf(t, addr, id)[0].ID
	elsewhere := rulesOf(t, addr, other)[0].ID

	if code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+unknownID+"/rules", nil); code != http.StatusNotFound {
		t.Errorf("GET rules of an unknown session = %d %s, want 404", code, body)
	}
	if code, body := revoke(t, addr, unknownID, rule); code != http.StatusNotFound {
		t.Errorf("DELETE a rule of an unknown session = %d %s, want 404", code, body)
	}
	for name, unknown := range map[string]string{"no rule": unknownID, "another session's rule": elsewhere} {
		if code, body := revoke(t, addr, id, unknown); code != http.StatusNotFound {
			t.Errorf("DELETE %s = %d %s, want 404", name, code, body)
		}
	}
	if code, body := revoke(t, addr, id, rule); code != http.StatusNoContent {
		t.Fatalf("DELETE the rule = %d %s, want 204", code, body)
	}
	if code, body := revoke(t, addr, id, rule); code != http.StatusNotFound {
		t.Errorf("DELETE the rule again = %d %s, want 404", code, body)
	}
	if got := rulesOf(t, addr, other); len(got) != 1 || got[0].ID != elsewhere {
		t.Errorf("the other session's rules = %+v, want its rule untouched", got)
	}
}

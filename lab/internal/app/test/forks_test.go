package app_test

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

func writesOrEchoes(t *testing.T) func(aitest.ChatRequest) aitest.Reply {
	return func(req aitest.ChatRequest) aitest.Reply {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case last.Role == "user" && last.Text == "Write it":
			return calling(t, fcall{"fs_write", `{"path":"note.txt","content":"kept"}`})
		case last.Role == "user" && last.Text == "List it":
			return calling(t, fcall{"fs_list", `{}`})
		}
		return aitest.ChatReply{Text: "Re " + lastUser(req)}
	}
}

func ruled(t *testing.T, dir string, rule policy.Rule) string {
	t.Helper()
	st, err := jsonl.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	sess, err := session.Sessions{Streams: st.Streams()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	scope := "rules/session/" + sess.ID()
	if _, err := (policy.StoredRules{Streams: st.Streams(), Scopes: []string{scope}}).Add(t.Context(), scope, rule); err != nil {
		t.Fatal(err)
	}
	return sess.ID()
}

func sessionRules(t *testing.T, dir, id string) []policy.StoredRule {
	t.Helper()
	st, err := jsonl.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	scope := "rules/session/" + id
	rules, err := policy.StoredRules{Streams: st.Streams(), Scopes: []string{scope}}.InForce(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func settingsStored(t *testing.T, dir, id string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, "settings", id+".json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func fork(t *testing.T, addr, id string, f chat.Fork) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/forks", f)
}

func forked(t *testing.T, addr, id string, f chat.Fork) chat.Summary {
	t.Helper()
	code, body := fork(t, addr, id, f)
	if code != http.StatusCreated {
		t.Fatalf("POST forks %+v = %d %s, want 201", f, code, body)
	}
	return decode[chat.Summary](t, body)
}

func remove(t *testing.T, addr, id string) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodDelete, addr, "/api/sessions/"+id, nil)
}

func listed(t *testing.T, addr string) map[string]chat.Summary {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sessions = %d %s, want 200", code, body)
	}
	out := map[string]chat.Summary{}
	for _, s := range decode[chat.Listing](t, body).Sessions {
		out[s.ID] = s
	}
	return out
}

func originOf(sum chat.Summary) chat.Origin {
	if sum.Origin == nil {
		return chat.Origin{}
	}
	return *sum.Origin
}

func itemOfType(t *testing.T, items []chat.Item, typ string) string {
	t.Helper()
	for _, it := range items {
		if it["type"] == typ {
			id, _ := it["id"].(string)
			return id
		}
	}
	t.Fatalf("no item is a %s", typ)
	return ""
}

func TestForks_AForkCopiesThePathTheSettingsAndTheRules(t *testing.T) {
	cfg := model(t, writesOrEchoes(t))
	cfg.Models.Frontier.BaseURL = cfg.Models.Agent.BaseURL
	src := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Deny})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	s := follow(t, addr, "")
	answered(t, s, addr, src, "One")
	answered(t, s, addr, src, "Two")
	want := chat.Settings{Model: config.AliasFrontier, Network: true}
	setSettings(t, addr, src, want)
	before := readThread(t, addr, src)
	entry := entryOf(t, before.Items, "assistant: Re One")

	sum := forked(t, addr, src, chat.Fork{Entry: entry})
	if sum.ID == src || sum.State != chat.Done || sum.Settings != want || sum.Title != "One" {
		t.Errorf("the fork = %+v, want a new done session titled One with the source's settings %+v", sum, want)
	}
	if got := originOf(sum); got != (chat.Origin{Session: src, Entry: entry}) {
		t.Errorf("the fork's origin = %+v, want the source %q at %q", got, src, entry)
	}
	s.until(t, "the fork's update", func(d delivered) bool {
		return d.event.Type == chat.TypeUpdated && d.event.Subject == sum.ID && stateOf(t, d).ID == sum.ID
	})
	thread := readThread(t, addr, sum.ID)
	if want := []string{"user: One", "assistant: Re One"}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("the fork's thread = %q, want %q", messages(thread.Items), want)
	}
	if originOf(thread.Session) != originOf(sum) || thread.Session.Settings != want {
		t.Errorf("the fork read again = %+v, want its origin and settings", thread.Session)
	}

	after := readThread(t, addr, src)
	if !slices.Equal(messages(after.Items), messages(before.Items)) || after.Session.Last != before.Session.Last || after.Session.Branches != before.Session.Branches {
		t.Errorf("the source after the fork = %+v %q, want it unchanged, %+v %q", after.Session, messages(after.Items), before.Session, messages(before.Items))
	}
	if after.Session.Origin != nil {
		t.Errorf("the source's origin = %+v, want none", after.Session.Origin)
	}
	l := listed(t, addr)
	if originOf(l[sum.ID]) != originOf(sum) || l[src].Origin != nil {
		t.Errorf("the listing's fork = %+v and source = %+v, want only the fork with an origin", l[sum.ID], l[src])
	}

	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	answered(t, s, addr, sum.ID, "Write it")
	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !slices.Equal(got, []string{chat.Refused}) {
		t.Errorf("the fork's write = %q, want Refused by the source's copied rule", got)
	}
	other := createSession(t, addr)
	answered(t, s, addr, other.ID, "Write it")
	if got := outcomesOf(readThread(t, addr, other.ID).Items); !slices.Equal(got, []string{chat.Ran}) {
		t.Errorf("another session's write = %q, want Ran", got)
	}
}

func TestForks_AForkWhileTheSourcesAnswerRuns(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return aitest.ChatReply{Text: "Re One"}
		}
		return aitest.ChatReply{Chunks: []string{"Slow", "."}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	src := createSession(t, addr).ID
	s := follow(t, addr, "")
	answered(t, s, addr, src, "One")
	entry := entryOf(t, readThread(t, addr, src).Items, "assistant: Re One")
	post(t, addr, src, chat.Message{Text: "Two"})
	gate.Await(t, 1)

	sum := forked(t, addr, src, chat.Fork{Entry: entry})
	if sum.State != chat.Done || originOf(sum) != (chat.Origin{Session: src, Entry: entry}) {
		t.Errorf("the fork = %+v, want done, from %q at %q", sum, src, entry)
	}
	if want := []string{"user: One", "assistant: Re One"}; !slices.Equal(messages(readThread(t, addr, sum.ID).Items), want) {
		t.Errorf("the fork's thread = %q, want %q", messages(readThread(t, addr, sum.ID).Items), want)
	}
	if got := readThread(t, addr, src).Session.State; got != chat.Running {
		t.Errorf("the source while forked = %s, want running", got)
	}
	gate.Open()
	s.until(t, "the source's answer to end", settled(t, src, chat.Done))
	thread := readThread(t, addr, src)
	if want := []string{"user: One", "assistant: Re One", "user: Two", "assistant: Slow."}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("the source's thread = %q, want %q", messages(thread.Items), want)
	}
	if thread.Session.Branches != 1 {
		t.Errorf("the source has %d branches, want 1", thread.Session.Branches)
	}
}

func TestForks_RefusesAnEntryThatIsntAStoredMessage(t *testing.T) {
	r := start(t, model(t, writesOrEchoes(t)))
	addr := waitForReady(t, r.log)
	src := createSession(t, addr).ID
	other := createSession(t, addr).ID
	s := follow(t, addr, "")
	answered(t, s, addr, src, "List it")
	answered(t, s, addr, other, "Elsewhere")
	items := readThread(t, addr, src).Items

	for _, f := range []chat.Fork{
		{},
		{Entry: "no-such-entry"},
		{Entry: itemOfType(t, items, "function_call")},
		{Entry: itemOfType(t, items, "function_call_output")},
		{Entry: entryOf(t, readThread(t, addr, other).Items, "user: Elsewhere")},
	} {
		if code, body := fork(t, addr, src, f); code != http.StatusBadRequest {
			t.Errorf("POST forks %+v = %d %s, want 400", f, code, body)
		}
	}
	if code, body := fork(t, addr, "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", chat.Fork{Entry: entryOf(t, items, "user: List it")}); code != http.StatusNotFound {
		t.Errorf("POST forks of an unknown session = %d %s, want 404", code, body)
	}
	if l := listed(t, addr); len(l) != 2 {
		t.Errorf("after refused forks the lab lists %d sessions, want 2", len(l))
	}
}

func TestDelete_RemovesTheSessionItsRulesAndItsSettings(t *testing.T) {
	cfg := model(t, writesOrEchoes(t))
	cfg.Models.Frontier.BaseURL = cfg.Models.Agent.BaseURL
	gone := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Deny})
	kept := ruled(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Deny})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	s := follow(t, addr, "")
	answered(t, s, addr, gone, "One")
	frontier := chat.Settings{Model: config.AliasFrontier, Network: true}
	setSettings(t, addr, gone, frontier)
	setSettings(t, addr, kept, frontier)

	if code, body := remove(t, addr, gone); code != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("DELETE = %d %s, want 204 with no body", code, body)
	}
	got := s.until(t, "the deletion's event", func(d delivered) bool { return d.event.Type == chat.TypeDeleted })
	if d := got[len(got)-1]; d.event.Subject != gone || decode[map[string]string](t, d.event.Data)["id"] != gone {
		t.Errorf("the deletion's event = %s %s, want the session %q", d.event.Subject, d.event.Data, gone)
	}
	if code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+gone, nil); code != http.StatusNotFound {
		t.Errorf("GET a deleted session = %d %s, want 404", code, body)
	}
	if code, body := remove(t, addr, gone); code != http.StatusNotFound {
		t.Errorf("DELETE a deleted session = %d %s, want 404", code, body)
	}
	if l := listed(t, addr); len(l) != 1 || l[kept].Settings != frontier {
		t.Errorf("the listing after the deletion = %+v, want only %q, its settings kept", l, kept)
	}

	fresh := createSession(t, addr)
	answered(t, s, addr, fresh.ID, "One")
	thread := readThread(t, addr, fresh.ID)
	if want := []string{"user: One", "assistant: Re One"}; !slices.Equal(messages(thread.Items), want) || thread.Session.Settings != (chat.Settings{Model: config.AliasAgent}) {
		t.Errorf("a new session doing the same work = %+v %q, want %q on the default settings", thread.Session, messages(thread.Items), want)
	}

	r.cancel()
	if code := r.exit(t); code != 0 {
		t.Fatalf("Run = %d", code)
	}
	if got := sessionRules(t, cfg.Data.Dir, gone); len(got) != 0 {
		t.Errorf("the deleted session's rules = %+v, want none", got)
	}
	if settingsStored(t, cfg.Data.Dir, gone) {
		t.Error("the deleted session's settings are still stored")
	}
	if got := sessionRules(t, cfg.Data.Dir, kept); len(got) != 1 {
		t.Errorf("the other session's rules = %+v, want its one rule", got)
	}
	if !settingsStored(t, cfg.Data.Dir, kept) {
		t.Error("the other session's settings are gone")
	}
}

func TestDelete_IsRefusedWhileTheAnswerRuns(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Slow", "."}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	id := createSession(t, addr).ID
	s := follow(t, addr, "")
	post(t, addr, id, chat.Message{Text: "One"})
	gate.Await(t, 1)

	if code, body := remove(t, addr, id); code != http.StatusConflict {
		t.Errorf("DELETE while the answer runs = %d %s, want 409", code, body)
	}
	if got := readThread(t, addr, id).Session.State; got != chat.Running {
		t.Errorf("after the refused deletion the session = %s, want running", got)
	}
	gate.Open()
	s.until(t, "the answer to end", settled(t, id, chat.Done))
	if code, body := remove(t, addr, id); code != http.StatusNoContent {
		t.Errorf("DELETE once the answer ends = %d %s, want 204", code, body)
	}
}

func TestDelete_DeletesAWaitingOrUnfinishedSession(t *testing.T) {
	cfg := model(t, writesOrEchoes(t))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_list", Effect: policy.Ask})
	crash := crashed(t, cfg.Data.Dir, "Where was I?")
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	waiting := createSession(t, addr).ID
	s := follow(t, addr, "")
	post(t, addr, waiting, chat.Message{Text: "List it"})
	s.until(t, "the answer to wait", settled(t, waiting, chat.Waiting))
	if got := readThread(t, addr, crash).Session.State; got != chat.Unfinished {
		t.Fatalf("the crashed session = %s, want unfinished", got)
	}

	for _, id := range []string{waiting, crash} {
		if code, body := remove(t, addr, id); code != http.StatusNoContent {
			t.Errorf("DELETE %s = %d %s, want 204", id, code, body)
		}
		if code, _ := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id, nil); code != http.StatusNotFound {
			t.Errorf("GET %s after its deletion = %d, want 404", id, code)
		}
	}
}

func TestDelete_AForkOutlivesItsSource(t *testing.T) {
	r := start(t, model(t, writesOrEchoes(t)))
	addr := waitForReady(t, r.log)
	src := createSession(t, addr).ID
	s := follow(t, addr, "")
	answered(t, s, addr, src, "One")
	entry := entryOf(t, readThread(t, addr, src).Items, "assistant: Re One")
	sum := forked(t, addr, src, chat.Fork{Entry: entry})

	if code, body := remove(t, addr, src); code != http.StatusNoContent {
		t.Fatalf("DELETE the source = %d %s, want 204", code, body)
	}
	answered(t, s, addr, sum.ID, "Two")
	thread := readThread(t, addr, sum.ID)
	if want := []string{"user: One", "assistant: Re One", "user: Two", "assistant: Re Two"}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("the fork after its source's deletion = %q, want %q", messages(thread.Items), want)
	}
	if got := originOf(thread.Session); got != (chat.Origin{Session: src, Entry: entry}) {
		t.Errorf("the fork's origin = %+v, want the deleted source %q at %q", got, src, entry)
	}
	if l := listed(t, addr); len(l) != 1 || originOf(l[sum.ID]).Session != src {
		t.Errorf("the listing = %+v, want only the fork, naming its source", l)
	}
}

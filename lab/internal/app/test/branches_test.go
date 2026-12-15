package app_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

func echoes(seen *requests) func(aitest.ChatRequest) aitest.Reply {
	return func(req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		return aitest.ChatReply{Text: "Re " + lastUser(req)}
	}
}

func answered(t *testing.T, s *stream, addr, id, text string) {
	t.Helper()
	post(t, addr, id, chat.Message{Text: text})
	s.until(t, "the answer to "+text+" to end", settled(t, id, chat.Done))
}

func entryOf(t *testing.T, items []chat.Item, message string) string {
	t.Helper()
	for _, it := range items {
		if m := messages([]chat.Item{it}); len(m) == 1 && m[0] == message {
			id, _ := it["id"].(string)
			return id
		}
	}
	t.Fatalf("no item is %q in %q", message, messages(items))
	return ""
}

func edit(t *testing.T, addr, id string, e chat.Edit) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/edits", e)
}

func edited(t *testing.T, s *stream, addr, id string, e chat.Edit) (chat.Summary, []delivered) {
	t.Helper()
	code, body := edit(t, addr, id, e)
	if code != http.StatusAccepted {
		t.Fatalf("POST edits %+v = %d %s, want 202", e, code, body)
	}
	got := s.until(t, "the edit's answer to end", settled(t, id, chat.Done))
	return decode[chat.Summary](t, body), got
}

func move(t *testing.T, addr, id string, m chat.Move) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/move", m)
}

func branchesOf(t *testing.T, addr, id string) []chat.Branch {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id+"/branches", nil)
	if code != http.StatusOK {
		t.Fatalf("GET branches = %d %s, want 200", code, body)
	}
	return decode[chat.BranchList](t, body).Branches
}

type shown struct {
	text     string
	messages int
	current  bool
}

func shownOf(bs []chat.Branch) []shown {
	var out []shown
	for _, b := range bs {
		out = append(out, shown{b.Text, b.Messages, b.Current})
	}
	return out
}

func TestBranches_EditsMakeBranchesListedNewestFirst(t *testing.T) {
	seen := &requests{}
	r := start(t, model(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	if sum.Branches != 0 || sum.Last != "" {
		t.Errorf("a new session's summary = %+v, want no branch and no last entry", sum)
	}
	if bs := branchesOf(t, addr, sum.ID); len(bs) != 0 {
		t.Errorf("a new session's branches = %+v, want none", bs)
	}
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "One")
	afterOne := readThread(t, addr, sum.ID).Session.Last
	answered(t, s, addr, sum.ID, "Two")

	thread := readThread(t, addr, sum.ID)
	bs := branchesOf(t, addr, sum.ID)
	if want := []shown{{"One", 4, true}}; !slices.Equal(shownOf(bs), want) {
		t.Fatalf("branches = %+v, want %+v", shownOf(bs), want)
	}
	if bs[0].Entry != entryOf(t, thread.Items, "user: One") || bs[0].Last != thread.Session.Last || bs[0].Time.IsZero() {
		t.Errorf("the one branch = %+v, want its first message's entry, the session's last entry, and a time", bs[0])
	}
	if thread.Session.Branches != 1 || thread.Session.Last == "" || thread.Session.Last == afterOne {
		t.Errorf("the session = %+v, want one branch and the last entry of the second answer", thread.Session)
	}

	two := entryOf(t, thread.Items, "user: Two")
	running, got := edited(t, s, addr, sum.ID, chat.Edit{Entry: two, Text: "Deux"})
	if running.State != chat.Running || running.Last != afterOne {
		t.Errorf("the edit's summary = %+v, want running from %q, where the edited message's answer began", running, afterOne)
	}
	if !slices.ContainsFunc(got, func(d delivered) bool {
		return d.event.Subject == sum.ID && stateOf(t, d).State == chat.Running && stateOf(t, d).Last == afterOne
	}) {
		t.Errorf("no update published the edited session running from %q; read %s", afterOne, describe(got))
	}
	reqs := seen.all()
	if got := reqs[len(reqs)-1].Messages; len(got) != 4 || lastUser(reqs[len(reqs)-1]) != "Deux" {
		t.Errorf("the edit's model call was sent %+v, want the instructions, One, its reply, and Deux", got)
	}
	thread = readThread(t, addr, sum.ID)
	if want := []string{"user: One", "assistant: Re One", "user: Deux", "assistant: Re Deux"}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("thread after the edit = %q, want %q", messages(thread.Items), want)
	}

	answered(t, s, addr, sum.ID, "Three")
	three := entryOf(t, readThread(t, addr, sum.ID).Items, "user: Three")
	edited(t, s, addr, sum.ID, chat.Edit{Entry: three, Text: "Trois"})
	one := entryOf(t, readThread(t, addr, sum.ID).Items, "user: One")
	edited(t, s, addr, sum.ID, chat.Edit{Entry: one, Text: "Uno"})

	thread = readThread(t, addr, sum.ID)
	if want := []string{"user: Uno", "assistant: Re Uno"}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("thread after editing the first message = %q, want %q", messages(thread.Items), want)
	}
	bs = branchesOf(t, addr, sum.ID)
	want := []shown{{"Uno", 2, true}, {"Trois", 6, false}, {"Three", 6, false}, {"Two", 4, false}}
	if !slices.Equal(shownOf(bs), want) {
		t.Fatalf("branches = %+v, want %+v", shownOf(bs), want)
	}
	if bs[2].Entry != three || bs[0].Entry != entryOf(t, thread.Items, "user: Uno") || bs[3].Entry != two {
		t.Errorf("the diverging entries = %q, %q, %q, want Uno's, %q, %q", bs[0].Entry, bs[2].Entry, bs[3].Entry, three, two)
	}
	for i := 1; i < len(bs); i++ {
		if bs[i].Time.After(bs[i-1].Time) {
			t.Errorf("branch %d's time %v is after branch %d's %v", i, bs[i].Time, i-1, bs[i-1].Time)
		}
	}
	if thread.Session.Branches != 4 || thread.Session.Last != bs[0].Last {
		t.Errorf("the session = %+v, want 4 branches and the current one's last entry %q", thread.Session, bs[0].Last)
	}
}

func TestBranches_MoveGoesToABranchsLastEntry(t *testing.T) {
	r := start(t, model(t, echoes(&requests{})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "One")
	answered(t, s, addr, sum.ID, "Two")
	thread := readThread(t, addr, sum.ID)
	edited(t, s, addr, sum.ID, chat.Edit{Entry: entryOf(t, thread.Items, "user: Two"), Text: "Deux"})

	bs := branchesOf(t, addr, sum.ID)
	if len(bs) != 2 || bs[1].Text != "Two" {
		t.Fatalf("branches = %+v, want Deux's, then Two's", shownOf(bs))
	}
	for _, m := range []chat.Move{{}, {Entry: entryOf(t, thread.Items, "user: One")}, {Entry: "no-such-entry"}} {
		if code, body := move(t, addr, sum.ID, m); code != http.StatusBadRequest {
			t.Errorf("POST move %+v = %d %s, want 400", m, code, body)
		}
	}
	if got := readThread(t, addr, sum.ID).Session.Last; got != bs[0].Last {
		t.Errorf("after refused moves the session ends at %q, want %q", got, bs[0].Last)
	}

	code, body := move(t, addr, sum.ID, chat.Move{Entry: bs[1].Last})
	if code != http.StatusOK {
		t.Fatalf("POST move = %d %s, want 200", code, body)
	}
	if got := decode[chat.Summary](t, body); got.Last != bs[1].Last || got.State != chat.Done || got.Branches != 2 {
		t.Errorf("the moved session = %+v, want done at %q with 2 branches", got, bs[1].Last)
	}
	s.until(t, "the move's update", func(d delivered) bool {
		return d.event.Type == chat.TypeUpdated && d.event.Subject == sum.ID && stateOf(t, d).Last == bs[1].Last
	})
	if want := []string{"user: One", "assistant: Re One", "user: Two", "assistant: Re Two"}; !slices.Equal(messages(readThread(t, addr, sum.ID).Items), want) {
		t.Errorf("thread after the move = %q, want %q", messages(readThread(t, addr, sum.ID).Items), want)
	}
	if want := []shown{{"Deux", 4, false}, {"Two", 4, true}}; !slices.Equal(shownOf(branchesOf(t, addr, sum.ID)), want) {
		t.Errorf("branches after the move = %+v, want %+v", shownOf(branchesOf(t, addr, sum.ID)), want)
	}
}

func TestBranches_AnEditIsOnlyOfAPersonsMessageOnTheBranch(t *testing.T) {
	r := start(t, model(t, echoes(&requests{})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "One")
	answered(t, s, addr, sum.ID, "Two")
	thread := readThread(t, addr, sum.ID)
	two := entryOf(t, thread.Items, "user: Two")
	edited(t, s, addr, sum.ID, chat.Edit{Entry: two, Text: "Deux"})
	before := readThread(t, addr, sum.ID).Session

	for _, e := range []chat.Edit{
		{Text: "Empty entry"},
		{Entry: entryOf(t, thread.Items, "assistant: Re One"), Text: "A reply"},
		{Entry: two, Text: "Off the branch"},
		{Entry: "no-such-entry", Text: "Unknown"},
		{Entry: entryOf(t, thread.Items, "user: One"), Text: " "},
	} {
		if code, body := edit(t, addr, sum.ID, e); code != http.StatusBadRequest {
			t.Errorf("POST edits %+v = %d %s, want 400", e, code, body)
		}
	}
	if after := readThread(t, addr, sum.ID).Session; after.Last != before.Last || after.Branches != before.Branches {
		t.Errorf("after refused edits the session = %+v, want it as it was, %+v", after, before)
	}
}

func TestBranches_EditAndMoveWaitForTheAnswer(t *testing.T) {
	gate := &aitest.Gate{}
	cfg := model(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return aitest.ChatReply{Text: "First."}
		}
		return aitest.ChatReply{Chunks: []string{"Slow", "."}, Hold: gate, HoldAfter: 1}
	})
	crash := crashed(t, cfg.Data.Dir, "Where was I?")
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "One")
	thread := readThread(t, addr, sum.ID)
	one, leaf := entryOf(t, thread.Items, "user: One"), thread.Session.Last

	post(t, addr, sum.ID, chat.Message{Text: "Two"})
	gate.Await(t, 1)
	if code, body := edit(t, addr, sum.ID, chat.Edit{Entry: one, Text: "Uno"}); code != http.StatusConflict {
		t.Errorf("an edit while the answer runs = %d %s, want 409", code, body)
	}
	if code, body := move(t, addr, sum.ID, chat.Move{Entry: leaf}); code != http.StatusConflict {
		t.Errorf("a move while the answer runs = %d %s, want 409", code, body)
	}
	gate.Open()
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	cut := readThread(t, addr, crash)
	if cut.Session.State != chat.Unfinished {
		t.Fatalf("the crashed session = %+v, want unfinished", cut.Session)
	}
	if code, body := edit(t, addr, crash, chat.Edit{Entry: entryOf(t, cut.Items, "user: Where was I?"), Text: "Again"}); code != http.StatusConflict {
		t.Errorf("an edit of an unfinished session = %d %s, want 409", code, body)
	}
	if code, body := move(t, addr, crash, chat.Move{Entry: cut.Session.Last}); code != http.StatusConflict {
		t.Errorf("a move in an unfinished session = %d %s, want 409", code, body)
	}
	if got := readThread(t, addr, crash).Session; got.State != chat.Unfinished || got.Last != cut.Session.Last {
		t.Errorf("after the refusals the crashed session = %+v, want it unfinished where it was", got)
	}
}

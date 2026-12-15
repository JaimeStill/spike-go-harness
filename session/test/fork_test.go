package session_test

import (
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func fork(t *testing.T, s *session.Session, to session.Sessions, entry string) *session.Session {
	t.Helper()
	forked, err := s.Fork(t.Context(), to, entry)
	if err != nil {
		t.Fatal(err)
	}
	return forked
}

func origin(t *testing.T, s session.Sessions, id string) session.Origin {
	t.Helper()
	o, err := s.Origin(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func copies(entries ...session.Entry) []session.Entry {
	var all []session.Entry
	for i, e := range entries {
		e.Position, e.Copied = store.Position(i+2), true
		all = append(all, e)
	}
	return all
}

func used(tokens int) session.Response {
	return session.Response{Call: 1, Model: "m", Usage: protocol.Usage{TotalTokens: tokens}}
}

func TestForkCopiesThePathIntoAnotherStore(t *testing.T) {
	for name, stores := range map[string]func(*testing.T) (from, to session.Sessions){
		"memory to jsonl": func(t *testing.T) (session.Sessions, session.Sessions) { return inMemory(), onDisk(t, t.TempDir()) },
		"jsonl to memory": func(t *testing.T) (session.Sessions, session.Sessions) { return onDisk(t, t.TempDir()), inMemory() },
		"the same store": func(*testing.T) (session.Sessions, session.Sessions) {
			s := inMemory()
			return s, s
		},
	} {
		t.Run(name, func(t *testing.T) {
			from, to := stores(t)
			parent := create(t, from)
			c := call("c1", ` {"n": 1.50} `)
			given := text("a")
			given.Input = true
			trunk := add(t, parent, given, used(5))
			add(t, parent, text("left behind"))
			move(t, parent, trunk[1].ID)
			branch := add(t, parent, item(c))
			branch = append(branch, add(t, parent, asking(branch[0]))...)
			add(t, parent, outputOf("c1", branch[0].ID), text("later"))
			before := stored(t, from, parent.ID())

			forked := fork(t, parent, to, branch[1].ID)
			want := copies(trunk[0], trunk[1], branch[0], branch[1])
			equal(t, "held", forked.Branch(), want)
			equal(t, "read", readAfter(t, to, forked.ID(), 0), want)
			equal(t, "waiting", forked.Waiting(), asking(branch[0]))
			equal(t, "origin", origin(t, to, forked.ID()), session.Origin(session.Fork{Session: parent.ID(), Entry: branch[1].ID, Copied: 4}))
			equal(t, "the parent's stream", stored(t, from, parent.ID()), before)

			if err := from.Delete(t.Context(), parent.ID()); err != nil {
				t.Fatal(err)
			}
			again := open(t, to, forked.ID())
			equal(t, "reopened after the parent's deletion", again.Branch(), want)
			own := add(t, again, outputOf("c1", branch[0].ID), used(7))
			if own[0].Copied || own[1].Copied || own[0].Parent != branch[1].ID {
				t.Errorf("the fork's own entries = %+v, want them after the copied ones and not copied", own)
			}
			equal(t, "a fork's copy of a named output", fork(t, again, from, own[1].ID).Branch(), copies(again.Branch()...))
			equal(t, "caught up", readAfter(t, to, forked.ID(), want[2].Position), append(want[3:], own...))
		})
	}
}

func TestUsageIsCountedOnceAcrossForks(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		first := create(t, handle())
		at := add(t, first, text("a"), used(1))
		second := fork(t, first, handle(), at[1].ID)
		at = add(t, second, used(10))
		third := fork(t, second, handle(), at[0].ID)
		add(t, third, used(100))
		total := 0
		for _, s := range []*session.Session{first, second, third} {
			for _, e := range readAfter(t, handle(), s.ID(), 0) {
				if r, ok := e.Data.(session.Response); ok && !e.Copied {
					total += r.Usage.TotalTokens
				}
			}
		}
		if total != 111 {
			t.Errorf("total usage = %d, want 111", total)
		}
		equal(t, "origin", origin(t, handle(), third.ID()), session.Origin(session.Fork{Session: second.ID(), Entry: at[0].ID, Copied: 3}))
	})
}

func TestForkBeforeTheFirstEntry(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		add(t, s, text("a"))
		forked := fork(t, s, handle(), "")
		equal(t, "origin", origin(t, handle(), forked.ID()), session.Origin(session.Fork{Session: s.ID()}))
		own := add(t, forked, text("b"))
		if own[0].Copied || own[0].Parent != "" {
			t.Errorf("the first entry = %+v, want a root of its own", own[0])
		}
		equal(t, "reopened", open(t, handle(), forked.ID()).Branch(), own)
	})
}

func TestForkRefusesWhatMoveDoes(t *testing.T) {
	s, to := create(t, inMemory()), inMemory()
	entries := add(t, s, item(call("c1", "{}")), output("c1"))
	forked, err := s.Fork(t.Context(), to, entries[0].ID)
	refused(t, "Fork", err, session.ErrUnanswered, s.ID(), "c1")
	if forked != nil {
		t.Error("Fork returned a session beside its error")
	}
	_, err = s.Fork(t.Context(), to, "z")
	refused(t, "Fork", err, session.ErrUnknownEntry, s.ID())
	for id, err := range to.List(t.Context(), "") {
		t.Errorf("a refused fork stored %q, %v", id, err)
	}
}

func TestAForkIsOneAppend(t *testing.T) {
	s := create(t, inMemory())
	leaf := add(t, s, text("a"), text("b"))[1].ID
	streams := &flaky{Streams: inMemory().Streams, fail: true}
	_, err := s.Fork(t.Context(), session.Sessions{Streams: streams}, leaf)
	refused(t, "Fork", err, errStore, s.ID())
	if streams.appends != 1 {
		t.Errorf("a fork made %d appends, want 1", streams.appends)
	}
}

func TestAForkCutShortIsUnreadable(t *testing.T) {
	sessions := inMemory()
	write(t, sessions, record("session/header", 1, `{"fork":{"session":"`+handWritten+`","entry":"b","copied":2}}`), record("session/item", 1, entryA))
	_, err := sessions.Open(t.Context(), handWritten)
	refused(t, "Open", err, nil, handWritten, "2 were copied")
}

func TestForkPanicsWithoutStreams(t *testing.T) {
	s := create(t, inMemory())
	defer func() {
		if got, want := recover(), "session: Session.Fork requires to.Streams"; got != want {
			t.Errorf("panic = %v, want %q", got, want)
		}
	}()
	_, _ = s.Fork(t.Context(), session.Sessions{}, "")
}

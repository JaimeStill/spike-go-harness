package session_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func startChild(t *testing.T, s *session.Session, callID string) *session.Session {
	t.Helper()
	started, err := s.Child(t.Context(), callID)
	if err != nil {
		t.Fatal(err)
	}
	return started
}

func listed(t *testing.T, s session.Sessions, parent string) []string {
	t.Helper()
	ids := []string{}
	for id, err := range s.List(t.Context(), parent) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func ids(sessions ...*session.Session) []string {
	all := []string{}
	for _, s := range sessions {
		all = append(all, s.ID())
	}
	slices.Sort(all)
	return all
}

func TestAChildLivesUnderItsParent(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		parent := create(t, handle())
		add(t, parent, text("a"))
		before := stored(t, handle(), parent.ID())
		const callID = "../Call: é/\x00|1"
		kid := startChild(t, parent, callID)
		equal(t, "the parent's stream", stored(t, handle(), parent.ID()), before)
		add(t, parent, text("the parent isn't stale"))
		if own, ok := strings.CutPrefix(kid.ID(), parent.ID()+"/"); !ok || strings.Contains(own, "/") {
			t.Errorf("the child's id = %q, want one segment under %q", kid.ID(), parent.ID())
		}
		if n := len(stored(t, handle(), kid.ID())); n != 1 || len(kid.Branch()) != 0 {
			t.Errorf("a new child's stream has %d records, want the header alone", n)
		}
		equal(t, "origin", origin(t, handle(), kid.ID()), session.Origin(session.Child{Session: parent.ID(), Call: callID}))
		equal(t, "a created session's origin", origin(t, handle(), parent.ID()), session.Origin(nil))

		own := add(t, kid, text("b"))
		equal(t, "reopened", open(t, handle(), kid.ID()).Branch(), own)
		equal(t, "read", readAfter(t, handle(), kid.ID(), 0), own)

		forked := fork(t, kid, handle(), own[0].ID)
		if strings.Contains(forked.ID(), "/") {
			t.Errorf("a child's fork has the id %q, want a top-level one", forked.ID())
		}
		equal(t, "the fork's origin", origin(t, handle(), forked.ID()), session.Origin(session.Fork{Session: kid.ID(), Entry: own[0].ID, Copied: 1}))
	})
}

func TestListing(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		if _, err := handle().Streams.Append(t.Context(), "sessions/notes", 0, record("note", 1, `1`)); err != nil {
			t.Fatal(err)
		}
		first, second := create(t, handle()), create(t, handle())
		forked := fork(t, first, handle(), "")
		one, two := startChild(t, first, "c1"), startChild(t, first, "c1")
		deep := startChild(t, one, "c1")
		equal(t, "top level", listed(t, handle(), ""), ids(first, second, forked))
		equal(t, "the first's children", listed(t, handle(), first.ID()), ids(one, two))
		equal(t, "a child's children", listed(t, handle(), one.ID()), ids(deep))
		equal(t, "no children", listed(t, handle(), second.ID()), ids())
		for _, err := range handle().List(t.Context(), "a") {
			refused(t, "List", err, store.ErrInvalidName)
		}
	})
}

func TestChildrenNestAsDeepAsNamesAllow(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		for range 12 {
			s = startChild(t, s, "c1")
			closeRoot(t, scratch(t, s))
		}
		open(t, handle(), s.ID())
		tooDeep, err := s.Child(t.Context(), "c1")
		refused(t, "Child", err, store.ErrInvalidName, "nested too deep")
		if tooDeep != nil {
			t.Error("Child returned a session beside its error")
		}
		equal(t, "children of the deepest", listed(t, handle(), s.ID()), ids())
		_, err = handle().Open(t.Context(), s.ID()+"/"+handWritten)
		refused(t, "Open", err, store.ErrInvalidName)
	})
}

func TestAStaleSessionStartsChildrenAndADeletedOneDoesNot(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		add(t, open(t, handle(), s.ID()), text("theirs"))
		startChild(t, s, "c1")
		if err := handle().Delete(t.Context(), s.ID()); err != nil {
			t.Fatal(err)
		}
		_, err := s.Child(t.Context(), "c1")
		refused(t, "Child", err, store.ErrNotFound, s.ID())
		equal(t, "children", listed(t, handle(), s.ID()), ids())
	})
}

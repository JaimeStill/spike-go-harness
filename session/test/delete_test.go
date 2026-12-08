package session_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func streamNames(t *testing.T, s session.Sessions) []string {
	t.Helper()
	names := []string{}
	for name, err := range s.Streams.List(t.Context(), "") {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, strings.TrimPrefix(name, "sessions/"))
	}
	slices.Sort(names)
	return names
}

func scratchCount(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func useScratch(t *testing.T, sessions ...*session.Session) {
	t.Helper()
	for _, s := range sessions {
		root := scratch(t, s)
		if err := root.WriteFile("note", []byte(s.ID()), 0o600); err != nil {
			t.Fatal(err)
		}
		closeRoot(t, root)
	}
}

func TestDeleteTakesDescendantsAndNothingElse(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		parent := create(t, handle())
		leaf := add(t, parent, text("a"))[0].ID
		doomed, sibling := startChild(t, parent, "c1"), startChild(t, parent, "c2")
		deep := startChild(t, doomed, "c1")
		deeper := startChild(t, deep, "c1")
		forked := fork(t, parent, handle(), leaf)
		forkedChild := fork(t, deep, handle(), "")
		useScratch(t, parent, doomed, sibling, deep, deeper, forked, forkedChild)

		if err := handle().Delete(t.Context(), doomed.ID()); err != nil {
			t.Fatal(err)
		}
		equal(t, "after deleting a child", streamNames(t, handle()), ids(parent, sibling, forked, forkedChild))
		if n := scratchCount(t, handle().ScratchDir); n != 4 {
			t.Errorf("%d scratch directories are left, want 4", n)
		}
		if err := handle().Delete(t.Context(), parent.ID()); err != nil {
			t.Fatal(err)
		}
		equal(t, "after deleting the parent", streamNames(t, handle()), ids(forked, forkedChild))
		if n := scratchCount(t, handle().ScratchDir); n != 2 {
			t.Errorf("%d scratch directories are left, want 2", n)
		}
		for _, s := range []*session.Session{forked, forkedChild} {
			open(t, handle(), s.ID())
			root := scratch(t, s)
			if got, err := root.ReadFile("note"); err != nil || string(got) != s.ID() {
				t.Errorf("the fork's scratch holds %q, %v", got, err)
			}
			closeRoot(t, root)
		}
		_, err := handle().Open(t.Context(), parent.ID())
		refused(t, "Open", err, store.ErrNotFound)
	})
}

func TestDeleteLeavesStreamsThatAreNoSessionOfIts(t *testing.T) {
	sessions := inMemory()
	s := create(t, sessions)
	for _, name := range []string{s.ID() + "0", s.ID() + "0/" + handWritten, s.ID() + "/notes"} {
		if _, err := sessions.Streams.Append(t.Context(), "sessions/"+name, 0, record("note", 1, `1`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	equal(t, "left", streamNames(t, sessions), []string{s.ID() + "/notes", s.ID() + "0", s.ID() + "0/" + handWritten})
}

func TestDeleteRefusesWhatIsNoID(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		useScratch(t, s)
		for _, id := range []string{"", "/", ".", "..", s.ID()[:8], s.ID() + "/", strings.ToUpper(handWritten)} {
			refused(t, "Delete", handle().Delete(t.Context(), id), store.ErrInvalidName)
		}
		equal(t, "left", streamNames(t, handle()), ids(s))
		if n := scratchCount(t, handle().ScratchDir); n != 1 {
			t.Errorf("%d scratch directories are left, want 1", n)
		}
	})
}

func TestDeletingAMissingSessionRemovesItsScratch(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s, kept := create(t, handle()), create(t, handle())
		kid := startChild(t, s, "c1")
		deep := startChild(t, kid, "c1")
		keptKid := startChild(t, kept, "c1")
		for range 2 {
			if err := handle().Delete(t.Context(), s.ID()); err != nil {
				t.Fatal(err)
			}
			useScratch(t, s, deep, kept, keptKid)
			if err := handle().Delete(t.Context(), kid.ID()); err != nil {
				t.Fatal(err)
			}
			if n := scratchCount(t, handle().ScratchDir); n != 3 {
				t.Errorf("%d scratch directories are left, want 3: the deleted child's descendant's goes", n)
			}
			useScratch(t, deep)
		}
		if err := handle().Delete(t.Context(), s.ID()); err != nil {
			t.Fatal(err)
		}
		if n := scratchCount(t, handle().ScratchDir); n != 2 {
			t.Errorf("%d scratch directories are left, want those of the session kept and its child", n)
		}
		equal(t, "left", streamNames(t, handle()), ids(kept, keptKid))
	})
}

func TestDeleteTakesAnUnreadableSession(t *testing.T) {
	sessions := inMemory()
	write(t, sessions, record("session/budget", 1, `{}`))
	if err := sessions.Delete(t.Context(), handWritten); err != nil {
		t.Fatal(err)
	}
	equal(t, "left", streamNames(t, sessions), []string{})
}

type failsDelete struct {
	store.Streams
	left    int
	deletes func(stream string)
}

func (f *failsDelete) Delete(ctx context.Context, stream string) error {
	if f.left == 0 {
		return errStore
	}
	f.left--
	f.deletes(stream)
	return f.Streams.Delete(ctx, stream)
}

func TestAnInterruptedDeleteCanBeFinished(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		for interrupted := range 4 {
			top := create(t, handle())
			one, two := startChild(t, top, "c1"), startChild(t, top, "c2")
			deep := startChild(t, one, "c1")
			family := []*session.Session{top, one, two, deep}
			useScratch(t, family...)

			deleted := 0
			partly := handle()
			partly.Streams = &failsDelete{Streams: partly.Streams, left: interrupted, deletes: func(stream string) {
				deleted++
				for _, name := range streamNames(t, handle()) {
					if strings.HasPrefix("sessions/"+name, stream+"/") {
						t.Errorf("%q was deleted before its descendant %q", stream, name)
					}
				}
				if n := scratchCount(t, handle().ScratchDir); n != len(family)-deleted {
					t.Errorf("%d scratch directories at stream deletion %d, want %d: each goes just before its stream", n, deleted, len(family)-deleted)
				}
			}}
			refused(t, "Delete", partly.Delete(t.Context(), top.ID()), errStore, top.ID())
			if n := len(streamNames(t, handle())); n != len(family)-interrupted {
				t.Errorf("%d streams are left after %d deletions, want %d", n, interrupted, len(family)-interrupted)
			}
			open(t, handle(), top.ID())
			if err := handle().Delete(t.Context(), top.ID()); err != nil {
				t.Fatal(err)
			}
			equal(t, "streams left", streamNames(t, handle()), []string{})
			if n := scratchCount(t, handle().ScratchDir); n != 0 {
				t.Errorf("%d scratch directories are left, want none", n)
			}
		}
	})
}

type startsLate struct {
	store.Streams
	start func()
}

func (s *startsLate) Delete(ctx context.Context, stream string) error {
	if start := s.start; start != nil {
		s.start = nil
		start()
	}
	return s.Streams.Delete(ctx, stream)
}

func TestDeleteFindsAChildStartedDuringIt(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		top := create(t, handle())
		startChild(t, top, "c1")
		during := handle()
		during.Streams = &startsLate{during.Streams, func() { useScratch(t, startChild(t, top, "c2")) }}
		if err := during.Delete(t.Context(), top.ID()); err != nil {
			t.Fatal(err)
		}
		equal(t, "left", streamNames(t, handle()), []string{})
		if n := scratchCount(t, handle().ScratchDir); n != 0 {
			t.Errorf("%d scratch directories are left, want none", n)
		}
	})
}

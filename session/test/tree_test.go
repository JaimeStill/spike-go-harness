package session_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func TestAppendChainsABatchFromTheLeaf(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		if got := s.Branch(); len(got) != 0 {
			t.Errorf("a new session's branch = %+v, want none", got)
		}
		before := time.Now()
		entries := append(add(t, s, text("one"), session.Response{Call: 1}), add(t, s, text("two"))...)
		after := time.Now()
		parent := ""
		for i, e := range entries {
			if e.Parent != parent || e.Position != store.Position(i+2) {
				t.Errorf("entry %d has parent %q and position %d, want %q and %d", i, e.Parent, e.Position, parent, i+2)
			}
			if id, err := uuid.Parse(e.ID); err != nil || id[6]>>4 != 7 {
				t.Errorf("entry %d has the id %q, want a UUIDv7", i, e.ID)
			}
			if e.Time != e.Time.UTC() || e.Time.Before(before.Round(0)) || e.Time.After(after.Round(0)) {
				t.Errorf("entry %d has time %v, want one from %v to %v in UTC", i, e.Time, before, after)
			}
			parent = e.ID
		}
		equal(t, "branch", s.Branch(), entries)
		equal(t, "items", s.Items(), []protocol.Item{text("one").Item, text("two").Item})

		again := open(t, handle(), s.ID())
		if again.ID() != s.ID() {
			t.Errorf("reopened id = %q, want %q", again.ID(), s.ID())
		}
		for i, e := range again.Branch() {
			if e.Time != entries[i].Time {
				t.Errorf("reopened entry %d has time %v, want %v", i, e.Time, entries[i].Time)
			}
		}
		equal(t, "reopened branch", again.Branch(), entries)
		equal(t, "reopened items", again.Items(), s.Items())
	})
}

func TestMoveMakesBranches(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		holds := func(what, want string) {
			t.Helper()
			for name, held := range map[string]*session.Session{"held": s, "reopened": open(t, handle(), s.ID())} {
				if got := texts(held.Items()); got != want {
					t.Errorf("%s, %s items = %q, want %q", what, name, got, want)
				}
			}
		}
		first := add(t, s, text("a"), text("b"), text("c"))
		move(t, s, first[0].ID)
		holds("after moving to a", "a")
		branch := add(t, s, text("d"))
		if branch[0].Parent != first[0].ID {
			t.Errorf("the branch's parent = %q, want %q", branch[0].Parent, first[0].ID)
		}
		holds("after appending d", "a d")
		move(t, s, first[2].ID)
		holds("after moving to the first branch's end", "a b c")
		move(t, s, "")
		holds("after moving before the first entry", "")
		root := add(t, s, text("e"))
		if root[0].Parent != "" {
			t.Errorf("the new root's parent = %q, want none", root[0].Parent)
		}
		holds("after appending e", "e")
		move(t, s, branch[0].ID)
		holds("after moving to the second branch", "a d")
		last := add(t, open(t, handle(), s.ID()), text("f"))
		if last[0].Parent != branch[0].ID {
			t.Errorf("a reopened session appended after %q, want %q", last[0].Parent, branch[0].ID)
		}
		var all []session.Entry
		for _, entries := range [][]session.Entry{first, branch, root, last} {
			all = append(all, entries...)
		}
		equal(t, "every entry", readAfter(t, handle(), s.ID(), 0), all)
	})
}

func TestLastIsTheEndOfTheBranch(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		ends := func(what string, want session.Entry, wantOK bool) {
			t.Helper()
			for name, held := range map[string]*session.Session{"held": s, "reopened": open(t, handle(), s.ID())} {
				got, ok := held.Last()
				equal(t, what+", "+name, got, want)
				if ok != wantOK {
					t.Errorf("%s, %s: Last says %t, want %t", what, name, ok, wantOK)
				}
			}
		}
		ends("a new session", session.Entry{}, false)
		first := add(t, s, text("a"), text("b"), session.Response{Call: 1})
		ends("after an append", first[2], true)
		move(t, s, first[0].ID)
		ends("after moving back", first[0], true)
		ends("after branching", add(t, s, text("c"))[0], true)
		move(t, s, "")
		ends("after moving before the first entry", session.Entry{}, false)
		move(t, s, first[2].ID)
		ends("after moving to the first branch's end", first[2], true)
	})
}

func TestLastCopiesNoMoreOfALongerBranch(t *testing.T) {
	s := create(t, inMemory())
	allocations := func() float64 { return testing.AllocsPerRun(100, func() { s.Last() }) }
	add(t, s, text("end"))
	short := allocations()
	for range 200 {
		add(t, s, text("more"))
	}
	add(t, s, text("end"))
	if long := allocations(); long != short {
		t.Errorf("Last allocates %v times on a branch of 202 entries and %v on one of 1", long, short)
	}
}

func TestMoveToTheLeafStoresNothing(t *testing.T) {
	sessions := inMemory()
	s := create(t, sessions)
	move(t, s, "")
	leaf := add(t, s, text("a"))[0].ID
	move(t, s, leaf)
	if got, err := s.Append(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("an append of nothing = %+v, %v", got, err)
	}
	if n := len(stored(t, sessions, s.ID())); n != 2 {
		t.Errorf("the stream has %d records, want the header and the entry", n)
	}
}

func TestMoveToAnUnknownEntry(t *testing.T) {
	sessions := inMemory()
	s := create(t, sessions)
	add(t, s, text("a"))
	other := add(t, create(t, sessions), text("b"))
	for _, entry := range []string{other[0].ID, s.ID(), "\xff"} {
		refused(t, "Move", s.Move(t.Context(), entry), session.ErrUnknownEntry, s.ID())
	}
	if got := texts(open(t, sessions, s.ID()).Items()); got != "a" {
		t.Errorf("items = %q, want a", got)
	}
}

func TestMoveWouldLeaveACallUnanswered(t *testing.T) {
	c1, c2 := call("c1", `{"n":1}`), call("c2", `{"n":2}`)
	again := call("c1", `{"n":3}`)
	asks, suspends := asksUnnamed, suspendsUnnamed
	cases := map[string]struct {
		data []session.Data
		ok   string
	}{
		"answered":                        {[]session.Data{text("a"), item(c1), output("c1"), text("b")}, "y-yy"},
		"two calls answered":              {[]session.Data{item(c1), item(c2), output("c1"), output("c2")}, "---y"},
		"pending":                         {[]session.Data{item(c1), session.Response{}, asks(c1), output("c1")}, "--yy"},
		"suspended":                       {[]session.Data{item(c1), suspends(c1)}, "-y"},
		"one of each":                     {[]session.Data{item(c1), item(c2), session.Stop{Pending: asks(c2).Pending, Suspended: suspends(c1).Suspended}}, "--y"},
		"a stop that lists one of two":    {[]session.Data{item(c1), item(c2), asks(c1), output("c2")}, "---y"},
		"a stop before the call":          {[]session.Data{asks(c1), item(c1)}, "y-"},
		"an output before the call":       {[]session.Data{output("c1"), item(c1)}, "y-"},
		"a reused id":                     {[]session.Data{item(c1), asks(c1), output("c1"), item(again), output("c1")}, "-yy-y"},
		"a reused id in one turn":         {[]session.Data{item(c1), item(again), output("c1"), asks(c1), output("c1")}, "---yy"},
		"a stop lists the reused id only": {[]session.Data{item(c1), item(again), output("c1"), asks(again)}, "---y"},
		"equal calls need two listings":   {[]session.Data{item(c1), item(c1), asks(c1), asks(c1, c1)}, "---y"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sessions := inMemory()
			s, entries := openVersion1(t, sessions, c.data...)
			add(t, s, text("on"))
			for i, want := range c.ok {
				before := len(stored(t, sessions, s.ID()))
				err := s.Move(t.Context(), entries[i].ID)
				if want == 'y' {
					if err != nil {
						t.Errorf("moving to entry %d: %v", i, err)
					}
					equal(t, "branch", s.Branch(), entries[:i+1])
					continue
				}
				refused(t, "Move", err, session.ErrUnanswered, entries[i].ID)
				if after := len(stored(t, sessions, s.ID())); after != before {
					t.Errorf("a refused move stored %d records", after-before)
				}
			}
		})
	}
}

func TestTheStopMustBeOnThePath(t *testing.T) {
	s := create(t, inMemory())
	c := call("c1", "{}")
	stopped := add(t, s, text("a"), item(c))
	stopped = append(stopped, add(t, s, asking(stopped[1]))...)
	move(t, s, stopped[0].ID)
	add(t, s, text("b"))
	refused(t, "Move", s.Move(t.Context(), stopped[1].ID), session.ErrUnanswered, "c1", "fetch")
	move(t, s, stopped[2].ID)
	equal(t, "waiting", s.Waiting(), asking(stopped[1]))
}

func TestACallWithNoStopIsReadable(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c := call("c1", "{}")
		added := add(t, s, text("a"), item(c))
		again := open(t, handle(), s.ID())
		equal(t, "branch", again.Branch(), added)
		equal(t, "waiting", again.Waiting(), session.Stop{})
		equal(t, "unanswered", session.Unanswered(again.Items()), []protocol.FunctionCall{c})
		waiting, stranded := unanswered(again)
		equal(t, "waiting calls", waiting, []protocol.FunctionCall(nil))
		equal(t, "stranded calls", stranded, []protocol.FunctionCall{c})
		add(t, again, output("c1"))
		equal(t, "unanswered after the output", session.Unanswered(again.Items()), []protocol.FunctionCall{})
	})
}

func TestWaitingFollowsTheBranch(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c1, c2, c3 := call("c1", `{"n":1}`), call("c2", `{"n":2}`), call("c3", `{"n":3}`)
		waits := func(what string, want session.Stop) {
			t.Helper()
			equal(t, what, s.Waiting(), want)
			equal(t, what+", reopened", open(t, handle(), s.ID()).Waiting(), want)
		}
		waits("a new session", session.Stop{})
		first := add(t, s, text("a"), item(c1), item(c2), item(c3))
		noRule := session.Pending{Entry: first[3].ID, Call: c3, Arguments: []byte(`{"n":3}`)}
		stop := session.Stop{Pending: append(asking(first[1]).Pending, noRule), Suspended: suspending(first[2]).Suspended}
		first = append(first, add(t, s, stop)...)
		waits("stopped", stop)
		add(t, s, output("c1"))
		waits("one answered", session.Stop{Pending: []session.Pending{noRule}, Suspended: suspending(first[2]).Suspended})
		add(t, s, output("c2"), suspending(first[3]))
		waits("an asked call suspended", suspending(first[3]))
		add(t, s, output("c3"))
		waits("all answered", session.Stop{})
		move(t, s, first[4].ID)
		waits("moved back to the stop", stop)
		move(t, s, first[0].ID)
		waits("moved before the calls", session.Stop{})
	})
}

func TestAStaleSession(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		for name, change := range map[string]func(*session.Session, string) error{
			"an append": func(s *session.Session, _ string) error {
				_, err := s.Append(t.Context(), text("theirs"))
				return err
			},
			"a move": func(s *session.Session, to string) error { return s.Move(t.Context(), to) },
		} {
			t.Run(name, func(t *testing.T) {
				s := create(t, handle())
				mine := add(t, s, text("a"), text("b"))
				other := open(t, handle(), s.ID())
				if err := change(other, mine[0].ID); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					got, err := s.Append(t.Context(), text("mine"))
					refused(t, "Append", err, store.ErrConflict, s.ID())
					if got != nil {
						t.Errorf("a conflicting append returned %+v", got)
					}
					_, err = s.Append(t.Context())
					refused(t, "Append of nothing", err, store.ErrConflict)
					refused(t, "Move", s.Move(t.Context(), mine[0].ID), store.ErrConflict, s.ID())
					refused(t, "Move to the leaf", s.Move(t.Context(), mine[1].ID), store.ErrConflict)
					equal(t, "held", s.Branch(), mine)
				}
				again := open(t, handle(), s.ID())
				equal(t, "reopened", again.Branch(), other.Branch())
				add(t, again, text("mine"))
			})
		}
	})
}

var errStore = errors.New("the store failed")

type flaky struct {
	store.Streams
	fail    bool
	stores  bool
	appends int
}

func (f *flaky) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	f.appends++
	if !f.fail {
		return f.Streams.Append(ctx, stream, at, records...)
	}
	if f.stores {
		if _, err := f.Streams.Append(ctx, stream, at, records...); err != nil {
			return 0, err
		}
	}
	return 0, errStore
}

func TestAFailedWriteLeavesTheSessionAsItWas(t *testing.T) {
	for name, stores := range map[string]bool{"nothing stored": false, "stored all the same": true} {
		for _, method := range []string{"Append", "Move"} {
			t.Run(method+", "+name, func(t *testing.T) {
				streams := &flaky{Streams: inMemory().Streams, stores: stores}
				sessions := session.Sessions{Streams: streams}
				s := create(t, sessions)
				before := add(t, s, text("a"), text("b"))
				try := func() error {
					if method == "Move" {
						return s.Move(t.Context(), before[0].ID)
					}
					_, err := s.Append(t.Context(), text("c"))
					return err
				}
				streams.fail = true
				refused(t, method, try(), errStore, s.ID())
				equal(t, "held", s.Branch(), before)
				streams.fail = false
				if stores {
					refused(t, method+" again", try(), store.ErrConflict)
					equal(t, "held", s.Branch(), before)
				} else if err := try(); err != nil {
					t.Errorf("%s again: %v", method, err)
				}
				if n := len(stored(t, sessions, s.ID())); n != 4 {
					t.Errorf("the stream has %d records, want 4: the write is stored once", n)
				}
			})
		}
	}
	t.Run("Create", func(t *testing.T) {
		s, err := session.Sessions{Streams: &flaky{Streams: inMemory().Streams, fail: true}}.Create(t.Context())
		refused(t, "Create", err, errStore)
		if s != nil {
			t.Error("Create returned a session beside its error")
		}
	})
}

type gated struct {
	store.Streams
	entered, release chan struct{}
}

func (g gated) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	g.entered <- struct{}{}
	<-g.release
	return g.Streams.Append(ctx, stream, at, records...)
}

func TestReadingDoesNotWaitOnAnAppend(t *testing.T) {
	sessions := inMemory()
	plain := create(t, sessions)
	before := add(t, plain, text("a"))
	g := gated{sessions.Streams, make(chan struct{}), make(chan struct{})}
	s := open(t, session.Sessions{Streams: g}, plain.ID())
	var group sync.WaitGroup
	group.Go(func() {
		if _, err := s.Append(t.Context(), text("b")); err != nil {
			t.Error(err)
		}
	})
	<-g.entered
	equal(t, "branch during an append", s.Branch(), before)
	equal(t, "items during an append", s.Items(), []protocol.Item{text("a").Item})
	equal(t, "waiting during an append", s.Waiting(), session.Stop{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := s.Append(ctx, text("c"))
	refused(t, "an append waiting its turn", err, context.Canceled)
	refused(t, "a move waiting its turn", s.Move(ctx, ""), context.Canceled)
	close(g.release)
	group.Wait()
	if got := texts(s.Items()); got != "a b" {
		t.Errorf("items = %q, want a b", got)
	}
}

func TestConcurrentUse(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		const writers, appends = 4, 8
		s := create(t, handle())
		root := add(t, s, text("root"))[0].ID
		done := make(chan struct{})
		var writing, reading sync.WaitGroup
		for range writers {
			writing.Go(func() {
				for n := range appends {
					entries, err := s.Append(t.Context(), text("x"), text("y"))
					if err != nil || entries[1].Parent != entries[0].ID {
						t.Errorf("Append = %+v, %v", entries, err)
						return
					}
					if n%4 == 3 {
						if err := s.Move(t.Context(), root); err != nil {
							t.Error(err)
						}
					}
				}
			})
		}
		for range 2 {
			reading.Go(func() {
				for {
					if len(s.Branch())%2 != 1 || len(s.Items())%2 != 1 {
						t.Error("a reader saw part of an append")
					}
					s.Waiting()
					select {
					case <-done:
						return
					default:
					}
				}
			})
		}
		writing.Wait()
		close(done)
		reading.Wait()
		equal(t, "reopened", open(t, handle(), s.ID()).Branch(), s.Branch())
		if n := len(readAfter(t, handle(), s.ID(), 0)); n != 1+writers*appends*2 {
			t.Errorf("%d entries are stored, want %d", n, 1+writers*appends*2)
		}
	})
}

func TestAppendAtAnotherPositionStoresNothing(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		for name, change := range map[string]func(*session.Session, string) error{
			"an append": func(s *session.Session, _ string) error {
				_, err := s.Append(t.Context(), text("theirs"))
				return err
			},
			"a move": func(s *session.Session, to string) error { return s.Move(t.Context(), to) },
			"a move there and back": func(s *session.Session, to string) error {
				leaf := s.Branch()[1].ID
				return errors.Join(s.Move(t.Context(), to), s.Move(t.Context(), leaf))
			},
		} {
			t.Run(name, func(t *testing.T) {
				s := create(t, handle())
				start := s.Position()
				first, err := s.AppendAt(t.Context(), start, text("a"), text("b"))
				if err != nil {
					t.Fatal(err)
				}
				at := first[1].Position
				if s.Position() != at || at != start+2 || open(t, handle(), s.ID()).Position() != at {
					t.Errorf("after two entries from %d the position is %d, want the last one's, %d", start, s.Position(), at)
				}
				if got, err := s.AppendAt(t.Context(), at); err != nil || len(got) != 0 || s.Position() != at {
					t.Errorf("an append of nothing = %+v, %v at %d", got, err, s.Position())
				}
				if err := change(s, first[0].ID); err != nil {
					t.Fatal(err)
				}
				held, position := s.Branch(), s.Position()
				for _, data := range [][]session.Data{{text("mine")}, nil} {
					got, err := s.AppendAt(t.Context(), at, data...)
					refused(t, "AppendAt", err, store.ErrConflict, s.ID())
					if got != nil {
						t.Errorf("a conflicting append returned %+v", got)
					}
				}
				equal(t, "held", s.Branch(), held)
				equal(t, "reopened", open(t, handle(), s.ID()).Branch(), held)
				if _, err := s.AppendAt(t.Context(), position, text("mine")); err != nil {
					t.Errorf("an append at the new position: %v", err)
				}
			})
		}
	})
}

func TestOfAppendsAtOnePositionOneSucceeds(t *testing.T) {
	s := create(t, inMemory())
	at := s.Position()
	const writers = 8
	errs := make(chan error, writers)
	for range writers {
		go func() {
			_, err := s.AppendAt(t.Context(), at, text("x"))
			errs <- err
		}()
	}
	stored := 0
	for range writers {
		if err := <-errs; err == nil {
			stored++
		} else if !errors.Is(err, store.ErrConflict) {
			t.Errorf("AppendAt = %v, want ErrConflict", err)
		}
	}
	if stored != 1 || len(s.Branch()) != 1 {
		t.Errorf("%d appends succeeded and %d entries are held, want 1 of each", stored, len(s.Branch()))
	}
}

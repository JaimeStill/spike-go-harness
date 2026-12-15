package session_test

import (
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func unfinished(t *testing.T, what string, handle func() session.Sessions, s *session.Session, want bool) {
	t.Helper()
	for name, held := range map[string]*session.Session{"held": s, "reopened": open(t, handle(), s.ID())} {
		if got := held.Unfinished(); got != want {
			t.Errorf("%s, %s: Unfinished = %v, want %v", what, name, got, want)
		}
	}
}

func TestUnfinishedFollowsTheStream(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		unfinished(t, "a new session", handle, s, false)
		first := add(t, s, session.Begin{}, text("a"), text("b"))
		unfinished(t, "an answer began", handle, s, true)
		move(t, s, first[2].ID)
		unfinished(t, "a move that stores nothing", handle, s, true)
		for _, outcome := range []session.Outcome{session.Finished, session.Stopped, session.Failed, session.Cancelled} {
			add(t, s, session.End{Outcome: outcome})
			unfinished(t, string(outcome), handle, s, false)
			add(t, s, session.Begin{})
			unfinished(t, "another answer began", handle, s, true)
		}
		add(t, s, session.Begin{}, text("c"))
		unfinished(t, "an unfinished answer was continued", handle, s, true)
		move(t, s, first[1].ID)
		unfinished(t, "a move onto a branch with a begin and no end", handle, s, false)
		add(t, s, text("d"))
		unfinished(t, "an append after the move", handle, s, false)
		whole := add(t, s, session.Begin{}, text("e"), session.End{Outcome: session.Finished})
		unfinished(t, "a whole answer in one append", handle, s, false)
		move(t, s, "")
		add(t, s, session.Begin{})
		unfinished(t, "an answer began on another root", handle, s, true)
		move(t, s, whole[0].ID)
		unfinished(t, "a move to a begin", handle, s, false)
	})
}

func TestAForkOrAChildOfAnUnfinishedSessionIsNotUnfinished(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		begun := add(t, s, session.Begin{}, text("a"))
		forked := fork(t, s, handle(), begun[1].ID)
		equal(t, "copied", forked.Branch(), copies(begun...))
		unfinished(t, "the fork", handle, forked, false)
		unfinished(t, "the session forked", handle, s, true)
		unfinished(t, "a fork at the begin", handle, fork(t, s, handle(), begun[0].ID), false)

		own := add(t, forked, session.Begin{})
		unfinished(t, "the fork's own answer", handle, forked, true)
		unfinished(t, "a fork of the fork", handle, fork(t, forked, handle(), own[0].ID), false)

		kid := startChild(t, s, "c1")
		unfinished(t, "a child", handle, kid, false)
		add(t, s, session.End{Outcome: session.Finished})
		add(t, kid, session.Begin{})
		unfinished(t, "the child's own answer", handle, kid, true)
		unfinished(t, "the child's parent", handle, s, false)
	})
}

func TestAStreamWithNoBegin(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		const aCall = `{"type":"function_call","call_id":"c1","name":"fetch","arguments":"{}"}`
		write(t, handle(),
			record("session/header", 1, `{}`),
			record("session/item", 1, entryA),
			record("session/response", 1, entryB),
			record("session/item", 1, `{"id":"c","parent":"b","time":"2026-07-01T12:00:00Z","item":`+aCall+`}`),
			record("session/item", 1, `{"id":"d","parent":"c","time":"2026-07-01T12:00:00Z","item":`+aCall+`}`),
			record("session/stop", 1, `{"id":"e","parent":"d","time":"2026-07-01T12:00:00Z","suspended":[`+aCall+`]}`),
		)
		s := open(t, handle(), handWritten)
		unfinished(t, "a stopped session", handle, s, false)
		c := protocol.FunctionCall{CallID: "c1", Name: "fetch", Arguments: "{}"}
		equal(t, "unanswered", s.Unanswered(), []session.OpenCall{
			{Entry: "c", Call: c, State: session.Waiting},
			{Entry: "d", Call: c, State: session.NeverStarted},
		})
	})
}

func TestTheModelIsSentItemsAlone(t *testing.T) {
	s := create(t, inMemory())
	c := call("c1", "{}")
	called := add(t, s, session.Begin{}, text("a"), item(c))
	add(t, s, start(called[2], "k1"), output("c1"), session.End{Outcome: session.Finished})
	equal(t, "items", s.Items(), []protocol.Item{text("a").Item, c, output("c1").Item})
}

func TestLastAnswerRunsFromItsBeginAcrossStopsAndCrashes(t *testing.T) {
	end := func(o session.Outcome) session.Data { return session.End{Outcome: o} }
	c := call("c1", "{}")
	type step func(t *testing.T, s *session.Session)
	adds := func(data ...session.Data) step {
		return func(t *testing.T, s *session.Session) { add(t, s, data...) }
	}
	moves := func(at int) step {
		return func(t *testing.T, s *session.Session) { move(t, s, s.Branch()[at].ID) }
	}
	asks := func(t *testing.T, s *session.Session) {
		add(t, s, asking(add(t, s, session.Begin{}, text("a"), item(c))[2]))
	}
	stops := func(t *testing.T, s *session.Session) { asks(t, s); add(t, s, end(session.Stopped)) }
	whole := adds(session.Begin{}, text("a"), used(1), end(session.Finished))
	cases := map[string]struct {
		steps    []step
		from, to int
		open     bool
	}{
		"no answer":                         {[]step{adds(text("a"), used(1))}, 0, 0, false},
		"a finished answer":                 {[]step{whole}, 0, 4, false},
		"an item after a finished answer":   {[]step{whole, adds(text("b"))}, 0, 4, false},
		"a second answer":                   {[]step{whole, adds(text("b"), session.Begin{}, text("c"))}, 5, 7, true},
		"after a failed answer":             {[]step{adds(session.Begin{}, end(session.Failed), session.Begin{})}, 2, 3, true},
		"after a cancelled answer":          {[]step{adds(session.Begin{}, end(session.Cancelled), session.Begin{})}, 2, 3, true},
		"a crash, continued":                {[]step{adds(session.Begin{}, text("a")), adds(session.Begin{}, used(1), end(session.Finished))}, 0, 5, false},
		"a stopped answer":                  {[]step{stops}, 0, 5, true},
		"a stopped answer, resumed":         {[]step{stops, adds(session.Begin{}, output("c1"), end(session.Finished))}, 0, 8, false},
		"a resume that failed and waits on": {[]step{stops, adds(session.Begin{}, end(session.Failed))}, 0, 7, false},
		"a resume after one that failed":    {[]step{stops, adds(session.Begin{}, end(session.Failed), session.Begin{})}, 7, 8, true},
		"a move into a finished answer":     {[]step{whole, moves(1)}, 0, 2, false},
		"an answer from inside another":     {[]step{whole, moves(1), adds(session.Begin{}, text("b"))}, 2, 4, true},
		"a move into a crashed answer":      {[]step{adds(session.Begin{}, text("a"), text("b")), moves(1)}, 0, 2, false},
		"an answer after that move":         {[]step{adds(session.Begin{}, text("a"), text("b")), moves(1), adds(session.Begin{})}, 2, 3, true},
		"a move to where a call waits":      {[]step{stops, moves(3)}, 0, 4, true},
		"a resume from there":               {[]step{stops, moves(3), adds(session.Begin{}, output("c1"))}, 0, 6, true},
		"a move ahead of where a call is":   {[]step{stops, moves(1), adds(session.Begin{})}, 2, 3, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
				s := create(t, handle())
				for _, step := range c.steps {
					step(t, s)
				}
				for name, held := range map[string]*session.Session{"held": s, "reopened": open(t, handle(), s.ID())} {
					entries, open := held.LastAnswer()
					equal(t, name, append([]session.Entry{}, entries...), append([]session.Entry{}, s.Branch()[c.from:c.to]...))
					if open != c.open {
						t.Errorf("%s: open = %v, want %v", name, open, c.open)
					}
				}
			})
		})
	}
}

func TestAForksAnswerGoesOnOnlyWhereACallWaits(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		begun := add(t, s, session.Begin{}, text("a"))
		cutOff := fork(t, s, handle(), begun[1].ID)
		if _, open := cutOff.LastAnswer(); open {
			t.Error("the answer copied with no end is open, want it left to the session it came from")
		}
		own := add(t, cutOff, session.Begin{})
		entries, open := cutOff.LastAnswer()
		equal(t, "the fork's own answer", entries, own)
		if !open {
			t.Error("the fork's own answer isn't open")
		}

		called := add(t, s, item(call("c1", "{}")))
		stop := add(t, s, asking(called[0]), session.End{Outcome: session.Stopped})
		waits := fork(t, s, handle(), stop[1].ID)
		add(t, waits, session.Begin{}, output("c1"))
		entries, open = waits.LastAnswer()
		equal(t, "the answer resumed in the fork", entries, waits.Branch())
		if !open {
			t.Error("the answer resumed in the fork isn't open")
		}
	})
}

func TestAUsageAnswersNoCallAndIsNotSent(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c := call("c1", "{}")
		add(t, s, session.Begin{}, item(c), session.Usage{Model: "vision", Tokens: protocol.Usage{TotalTokens: 3}})
		equal(t, "items", s.Items(), []protocol.Item{c})
		if open := s.Unanswered(); len(open) != 1 {
			t.Errorf("open calls = %+v, want c1 alone", open)
		}
		unfinished(t, "after a usage", handle, s, true)
	})
}

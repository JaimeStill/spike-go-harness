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

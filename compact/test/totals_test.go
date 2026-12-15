package compact_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func tokens(n int) protocol.Usage {
	return protocol.Usage{
		InputTokens: 1 * n, OutputTokens: 10 * n, TotalTokens: 100 * n,
		InputTokensDetails:  protocol.InputTokensDetails{CachedTokens: 1000 * n},
		OutputTokensDetails: protocol.OutputTokensDetails{ReasoningTokens: 10000 * n},
	}
}

func replied(model string, n int) session.Data {
	return session.Response{Model: model, Usage: tokens(n)}
}

func handed(model string, n int) session.Data { return session.Usage{Model: model, Tokens: tokens(n)} }

func checkTotals(t *testing.T, what string, got, want compact.Totals) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %+v, want %+v", what, got, want)
	}
}

func sessionTotal(t *testing.T, sessions session.Sessions, s *session.Session) compact.Totals {
	t.Helper()
	got, err := compact.SessionTotal(t.Context(), sessions, s.ID())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTotalIsSplitByModel(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		entries := add(t, create(t, sessions),
			session.Begin{}, handed("vision", 1), handed("vision", 2), replied("agent", 3), handed("agent", 4), replied("frontier", 5), session.End{Outcome: session.Finished})
		checkTotals(t, "total", compact.Total(entries...), compact.Totals{"vision": tokens(3), "agent": tokens(7), "frontier": tokens(5)})
	})
}

func TestNothingUsedIsAnEmptyTotalToAddTo(t *testing.T) {
	total := compact.Total()
	checkTotals(t, "total", total, compact.Totals{})
	total.Add(session.Entry{Data: replied("agent", 1)})
	checkTotals(t, "total", total, compact.Totals{"agent": tokens(1)})
}

func TestASessionsTotalCoversEveryBranch(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		trunk := add(t, s, replied("agent", 1), replied("agent", 2))
		if err := s.Move(t.Context(), trunk[0].ID); err != nil {
			t.Fatal(err)
		}
		add(t, s, handed("vision", 4), replied("agent", 8))
		if err := s.Move(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		add(t, s, replied("frontier", 16))
		checkTotals(t, "the branch's", compact.Total(s.Branch()...), compact.Totals{"frontier": tokens(16)})
		checkTotals(t, "the session's", sessionTotal(t, sessions, s), compact.Totals{"agent": tokens(11), "vision": tokens(4), "frontier": tokens(16)})
	})
}

func TestAForksCopiesAreInNoTotal(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		last := add(t, s, session.Begin{}, handed("vision", 1), replied("agent", 2))[2]
		forked, err := s.Fork(t.Context(), sessions, last.ID)
		if err != nil {
			t.Fatal(err)
		}
		checkTotals(t, "the new fork's", sessionTotal(t, sessions, forked), compact.Totals{})
		add(t, forked, handed("vision", 4), replied("agent", 8))
		own := compact.Totals{"vision": tokens(4), "agent": tokens(8)}
		checkTotals(t, "the fork's", sessionTotal(t, sessions, forked), own)
		checkTotals(t, "the fork's branch's", compact.Total(forked.Branch()...), own)
		checkTotals(t, "the session's", sessionTotal(t, sessions, s), compact.Totals{"vision": tokens(1), "agent": tokens(2)})
	})
}

func TestTheTotalOfAnUnknownSessionIsAnError(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		got, err := compact.SessionTotal(t.Context(), sessions, "0198c5f2-0000-7000-8000-000000000001")
		if !errors.Is(err, store.ErrNotFound) || got != nil {
			t.Errorf("SessionTotal = %+v, %v, want none and store.ErrNotFound", got, err)
		}
	})
}

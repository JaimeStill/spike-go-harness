package agent_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	approved  = 'a'
	denied    = 'd'
	resuspend = 's'
	cutOff    = 'x'
	allowed   = 'n'
	refused   = 'r'
	asked     = 'q'
	suspends  = 'u'
)

var errSettled = errors.New("every call is settled")

type sharedCalls struct {
	sessions session.Sessions
	store    *watched
	agent    agent.Agent
	id       string
	runs     map[string]int
	open     map[string]bool
	waits    map[string]bool
	entries  map[string]string
}

func plan(args string) byte {
	var made struct{ Plan string }
	if err := json.Unmarshal([]byte(args), &made, json.MatchCaseInsensitiveNames(true)); err != nil {
		panic(err)
	}
	return made.Plan[0]
}

func leaveCalls(t *testing.T, client *ai.Client, plans, ids string) *sharedCalls {
	t.Helper()
	sessions, w, in := watching(t, user("hi"))
	s := &sharedCalls{
		sessions: sessions, store: w, id: in.Session.ID(),
		runs: map[string]int{}, open: map[string]bool{}, waits: map[string]bool{}, entries: map[string]string{},
	}
	s.agent = agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1,
		Trusted: sources(tool.Tool{Name: "work", Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
			args := string(c.Arguments)
			s.runs[args]++
			if p := plan(args); s.runs[args] == 1 && (p == resuspend || p == suspends) {
				return tool.Result{}, tool.ErrSuspend
			}
			return tool.Text("worked"), nil
		}}),
		Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
			switch plan(string(c.Arguments)) {
			case refused:
				return policy.Deny, nil
			case asked:
				return policy.Ask, nil
			}
			return policy.Allow, nil
		}),
	}
	add(t, in.Session, session.Begin{})
	var stop session.Stop
	var starts []session.Data
	for i := range plans {
		args := fmt.Sprintf(`{"call":%d,"plan":%q}`, i, plans[i:i+1])
		fc := protocol.FunctionCall{CallID: ids[i : i+1], Name: "work", Arguments: args}
		stored, err := in.Session.Append(t.Context(), session.Item{Item: fc})
		if err != nil {
			t.Fatal(err)
		}
		s.open[args], s.entries[stored[0].ID] = true, args
		switch plans[i] {
		case approved, denied, resuspend:
			stop.Suspended, s.waits[args] = append(stop.Suspended, fc), true
		case cutOff:
			starts = append(starts, session.ToolStart{Entry: stored[0].ID, Arguments: []byte(args), RunKey: "lost"})
		}
	}
	add(t, in.Session, session.Response{Call: 1, Model: served})
	if len(stop.Suspended) > 0 {
		add(t, in.Session, stop)
	}
	add(t, in.Session, starts...)
	w.batches = nil
	return s
}

func (s *sharedCalls) goOn(t *testing.T) error {
	t.Helper()
	in := agent.Answer{Session: open(t, s.sessions, s.id), Before: func(context.Context, int) ([]protocol.Item, error) { return nil, errSettled }}
	var decisions []agent.Decision
	for _, c := range in.Session.Unanswered() {
		if c.State == session.Waiting {
			decisions = append(decisions, agent.Decision{CallID: c.Call.CallID, Approve: plan(c.Call.Arguments) != denied})
		}
	}
	seq := s.agent.Run(t.Context(), in)
	if len(decisions) > 0 {
		seq = s.agent.Resume(t.Context(), in, decisions)
	}
	r := collect(t, handling(seq, func(e agent.Event) {
		switch e := e.(type) {
		case agent.Appended:
			s.follow(e.Entries)
		case agent.ToolResult:
			delete(s.open, e.Call.Arguments)
			delete(s.waits, e.Call.Arguments)
		}
	}))
	return r.err
}

func (s *sharedCalls) follow(entries []session.Entry) {
	for _, e := range entries {
		switch data := e.Data.(type) {
		case session.ToolStart:
			delete(s.waits, s.entries[data.Entry])
		case session.Stop:
			for _, p := range data.Pending {
				s.waits[p.Call.Arguments] = true
			}
			for _, fc := range data.Suspended {
				s.waits[fc.Arguments] = true
			}
		}
	}
}

func (s *sharedCalls) check(t *testing.T, want map[string]bool, waiting bool) {
	t.Helper()
	reopened := open(t, s.sessions, s.id)
	got := map[string]bool{}
	for _, c := range reopened.Unanswered() {
		if waiting && c.State != session.Waiting {
			t.Errorf("call %s is %s, want it closed or waiting", c.Call.Arguments, c.State)
		}
		if !waiting && (c.State == session.Waiting) != s.waits[c.Call.Arguments] {
			t.Errorf("call %s is %s, want it waiting %v", c.Call.Arguments, c.State, s.waits[c.Call.Arguments])
		}
		got[c.Call.Arguments] = true
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("reopened after %q, the session's open calls are %v, want %v", s.store.batches, got, want)
	}
}

func (s *sharedCalls) finish(t *testing.T) {
	t.Helper()
	for range 4 {
		if err := s.goOn(t); errors.Is(err, errSettled) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	s.check(t, map[string]bool{}, false)
	for args, runs := range s.runs {
		most := map[byte]int{approved: 1, allowed: 1, asked: 1, resuspend: 2, suspends: 2}[plan(args)]
		if runs > most {
			t.Errorf("call %s ran %d times, want at most %d", args, runs, most)
		}
	}
}

func eachPlan(visit func(plans, ids string)) {
	const all = "adsxnrqu"
	for _, a := range all {
		for _, b := range all {
			if a != cutOff || b != cutOff {
				visit(string([]rune{a, b}), "11")
			}
		}
	}
	for _, plans := range []string{"sda", "sdd", "ssd", "sdr", "sxd", "dax", "xdr", "dxr", "snr", "srq", "uqr", "uru", "qur", "qxr", "rna"} {
		visit(plans, "111")
		visit(plans, "121")
	}
}

func TestCallsThatShareAnIDAreSettledApartWhereverACrashCutsTheAnswer(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	eachPlan(func(plans, ids string) {
		for crash := 0; ; crash++ {
			crashed := false
			t.Run(fmt.Sprintf("%s as %s, cut off after %d appends", plans, ids, crash), func(t *testing.T) {
				s := leaveCalls(t, client, plans, ids)
				s.store.during = func([]string) error {
					if len(s.store.batches) < crash {
						return nil
					}
					crashed = true
					return errFull
				}
				_ = s.goOn(t)
				s.check(t, s.open, false)
				s.store.during = nil
				s.finish(t)
			})
			if !crashed || t.Failed() {
				return
			}
		}
	})
}

func TestAFailedAnswerClosesOnlyTheCallsThatDoNotWait(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	eachPlan(func(plans, ids string) {
		for at := 1; ; at++ {
			broke := false
			t.Run(fmt.Sprintf("%s as %s, failed at append %d", plans, ids, at+1), func(t *testing.T) {
				s := leaveCalls(t, client, plans, ids)
				s.store.during = func(batch []string) error {
					if len(s.store.batches) != at || broke || isEnd(batch) {
						return nil
					}
					broke = true
					return errFull
				}
				if err := s.goOn(t); !broke {
					return
				} else if !errors.Is(err, errFull) {
					t.Errorf("error = %v, want the store's", err)
				}
				if last := s.store.batches[len(s.store.batches)-1]; len(s.store.batches) != at+1 || last[len(last)-1] != "end" || strings.Contains(fmt.Sprint(last), "tool_start") {
					t.Errorf("appends = %q, want the closing one last", s.store.batches)
				}
				s.check(t, s.waits, true)
				if open(t, s.sessions, s.id).Unfinished() {
					t.Error("the session is unfinished, want the closing append to have ended it")
				}
			})
			if !broke || t.Failed() {
				return
			}
		}
	})
}

func TestIdenticalCallsAreSettledByTheirDecisions(t *testing.T) {
	first := protocol.FunctionCall{CallID: "1", Name: "wait", Arguments: `{}`}
	twin := protocol.FunctionCall{CallID: "1", Name: "lookup", Arguments: `{}`}
	in := unanswered(t, first, twin, twin, twin)
	client, _ := serve(t, textReply(t, "never"))
	suspend := true
	var looked []string
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(new([]string), &suspend), lookup(&looked)),
	}.Resume(t.Context(), in, []agent.Decision{{CallID: "1", Approve: true}, {CallID: "1"}, {CallID: "1", Approve: true}, {CallID: "1", Approve: true}}))
	if len(looked) != 2 || len(r.results) != 3 {
		t.Errorf("lookups %d, results %d, want the two approved and all three answered", len(looked), len(r.results))
	}
	if left := in.Session.Waiting(); len(in.Session.Unanswered()) != 1 || !slices.Equal(left.Suspended, []protocol.FunctionCall{first}) {
		t.Errorf("the session still waits on %+v, want the suspended call alone", left)
	}
}

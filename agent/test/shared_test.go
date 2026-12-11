package agent_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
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
	cutWaits  = 'v'
	allowed   = 'n'
	refused   = 'r'
	asked     = 'q'
	suspends  = 'u'
)

var (
	errSettled = errors.New("every call is settled")
	identical  = protocol.FunctionCall{Status: protocol.StatusCompleted, CallID: "c1", Name: "work", Arguments: `{}`}
)

type sharedCalls struct {
	sessions session.Sessions
	store    *watched
	agent    agent.Agent
	id       string
	plans    string
	order    []string
	next     int
	running  string
	runs     map[string]int
	open     map[string]bool
	waits    map[string]bool
	keys     map[string]string
	used     map[string]bool
	first    func(t *testing.T) error
}

func (s *sharedCalls) plan(entry string) byte { return s.plans[slices.Index(s.order, entry)] }

func (s *sharedCalls) checking() string {
	for _, entry := range s.order[s.next:] {
		if s.open[entry] {
			return entry
		}
	}
	panic("the policy is asked about no open call")
}

func sharing(t *testing.T, client *ai.Client, plans string) (*sharedCalls, agent.Answer) {
	t.Helper()
	sessions, w, in := watching(t, user("hi"))
	s := &sharedCalls{
		sessions: sessions, store: w, id: in.Session.ID(), plans: plans,
		runs: map[string]int{}, open: map[string]bool{}, waits: map[string]bool{}, keys: map[string]string{}, used: map[string]bool{},
	}
	s.agent = agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1,
		Trusted: sources(tool.Tool{Name: "work", Facts: tool.Facts{ReplaySafe: true}, Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
			entry := s.running
			s.runs[entry]++
			if key, cut := s.keys[entry]; cut && c.RunKey != key || !cut && (c.RunKey == "" || s.used[c.RunKey]) {
				t.Errorf("run %d of call %s has the key %q, want %q, or a new one when that is empty", s.runs[entry], entry, c.RunKey, key)
			}
			s.keys[entry], s.used[c.RunKey] = c.RunKey, true
			if p := s.plan(entry); s.runs[entry] == 1 && (p == resuspend || p == suspends || p == cutWaits) {
				return tool.Result{}, tool.ErrSuspend
			}
			return tool.Text("worked as " + entry), nil
		}}),
		Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
			switch s.plan(s.checking()) {
			case refused:
				return policy.Deny, nil
			case asked:
				return policy.Ask, nil
			}
			return policy.Allow, nil
		}),
	}
	return s, in
}

func leaveCalls(t *testing.T, plans string) *sharedCalls {
	t.Helper()
	client, _ := serve(t, textReply(t, "never"))
	s, in := sharing(t, client, plans)
	s.first = s.goOn
	add(t, in.Session, session.Begin{})
	var stop session.Stop
	var starts []session.Data
	for i := range plans {
		stored, err := in.Session.Append(t.Context(), session.Item{Item: identical})
		if err != nil {
			t.Fatal(err)
		}
		s.follow(stored)
		switch entry := stored[0].ID; plans[i] {
		case approved, denied, resuspend:
			stop.Suspended, s.waits[entry] = append(stop.Suspended, session.Suspended{Entry: entry, Call: identical}), true
		case cutOff, cutWaits:
			key := "lost " + entry
			s.keys[entry], s.used[key] = key, true
			starts = append(starts, session.ToolStart{Entry: entry, Arguments: []byte(`{}`), RunKey: key})
		}
	}
	add(t, in.Session, session.Response{Call: 1, Model: served})
	if len(stop.Suspended) > 0 {
		add(t, in.Session, stop)
	}
	add(t, in.Session, starts...)
	s.store.batches = nil
	return s
}

func makeCalls(t *testing.T, plans string) *sharedCalls {
	t.Helper()
	calls := slices.Repeat([]call{{identical.CallID, identical.Name, identical.Arguments}}, len(plans))
	client, _ := serve(t, withNoID(toolReply(t, calls...)), textReply(t, "never"))
	s, in := sharing(t, client, plans)
	in.Input = []protocol.Item{user("work")}
	s.agent.Hooks = beforeModel(func(_ context.Context, call int) ([]protocol.Item, error) {
		if call > 1 {
			return nil, errSettled
		}
		return nil, nil
	})
	s.agent.MaxCalls = 2
	s.first = func(t *testing.T) error {
		t.Helper()
		return s.watch(t, s.agent.Run(t.Context(), in))
	}
	return s
}

func (s *sharedCalls) goOn(t *testing.T) error {
	t.Helper()
	in := agent.Answer{Session: open(t, s.sessions, s.id)}
	a := s.agent
	a.Hooks = beforeModel(func(context.Context, int) ([]protocol.Item, error) { return nil, errSettled })
	var decisions []agent.Decision
	for _, c := range in.Session.Unanswered() {
		if c.State == session.Waiting {
			decisions = append(decisions, agent.Decision{Entry: c.Entry, Approve: s.plan(c.Entry) != denied})
		}
	}
	slices.Reverse(decisions)
	seq := a.Run(t.Context(), in)
	if len(decisions) > 0 {
		seq = a.Resume(t.Context(), in, decisions)
	}
	return s.watch(t, seq)
}

func (s *sharedCalls) watch(t *testing.T, seq events) error {
	t.Helper()
	s.next = 0
	return collect(t, handling(seq, func(e agent.Event) {
		if e, ok := e.(agent.Appended); ok {
			s.follow(e.Entries)
		}
	})).err
}

func (s *sharedCalls) follow(entries []session.Entry) {
	carriedOut := func(entry string) { s.next = slices.Index(s.order, entry) + 1 }
	waits := func(entry string) {
		if s.waits[entry] {
			return
		}
		carriedOut(entry)
		s.waits[entry] = true
		delete(s.keys, entry)
	}
	for _, e := range entries {
		switch data := e.Data.(type) {
		case session.Item:
			switch data.Item.(type) {
			case protocol.FunctionCall:
				s.open[e.ID], s.order = true, append(s.order, e.ID)
			case protocol.FunctionCallOutput:
				carriedOut(data.Answers)
				delete(s.open, data.Answers)
				delete(s.waits, data.Answers)
			}
		case session.ToolStart:
			s.running = data.Entry
			delete(s.waits, data.Entry)
		case session.Stop:
			for _, p := range data.Pending {
				waits(p.Entry)
			}
			for _, c := range data.Suspended {
				waits(c.Entry)
			}
		}
	}
}

func (s *sharedCalls) check(t *testing.T, want map[string]bool) *session.Session {
	t.Helper()
	reopened := open(t, s.sessions, s.id)
	got := map[string]bool{}
	for _, c := range reopened.Unanswered() {
		if c.Call != identical {
			t.Fatalf("the session holds the call %+v, want each to be %+v", c.Call, identical)
		}
		if (c.State == session.Waiting) != s.waits[c.Entry] {
			t.Errorf("call %s is %s, want it waiting %v", c.Entry, c.State, s.waits[c.Entry])
		}
		got[c.Entry] = true
	}
	if !maps.Equal(got, want) {
		t.Errorf("reopened after %q, the session's open calls are %v, want %v", s.store.batches, got, want)
	}
	return reopened
}

func (s *sharedCalls) finish(t *testing.T, crashed bool) {
	t.Helper()
	for range 4 {
		if err := s.goOn(t); errors.Is(err, errSettled) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	outputs := map[string]string{}
	for _, e := range s.check(t, nil).Branch() {
		item, _ := e.Data.(session.Item)
		if out, ok := item.Item.(protocol.FunctionCallOutput); ok {
			outputs[item.Answers] += text(out)
		}
	}
	for _, entry := range s.order {
		p, reruns := s.plan(entry), s.agent.MaxReruns > 0
		wants := []string{"worked as " + entry}
		switch {
		case p == refused:
			wants = []string{`{"error":"the policy denies this call of tool work"}`}
		case p == denied:
			wants = []string{`{"error":"the person denied the call"}`}
		case p == cutOff && !reruns:
			wants = []string{interrupted}
		case crashed && !reruns:
			wants = append(wants, interrupted)
		}
		if !slices.Contains(wants, outputs[entry]) {
			t.Errorf("call %s, planned %c, is answered %q, want one of %q", entry, p, outputs[entry], wants)
		}
		most := map[byte]int{approved: 1, allowed: 1, asked: 1, resuspend: 2, suspends: 2, cutWaits: 1}[p]
		if reruns {
			most++
			if p == cutOff || p == cutWaits {
				most++
			}
		}
		if s.runs[entry] > most {
			t.Errorf("call %s, planned %c, ran %d times, want at most %d", entry, p, s.runs[entry], most)
		}
	}
}

type startCalls = func(*testing.T) *sharedCalls

func eachCase(visit func(name string, start startCalls)) {
	left := func(plans string) {
		visit(plans, func(t *testing.T) *sharedCalls { return leaveCalls(t, plans) })
	}
	fromTheModel := func(plans string) {
		visit(plans+", from the model", func(t *testing.T) *sharedCalls { return makeCalls(t, plans) })
	}
	eachPair("adsxnrqu", "adsxnrqu", left)
	eachPair("nrqu", "nrqu", fromTheModel)
	for _, plans := range []string{"sxa", "xsd", "uru"} {
		left(plans)
	}
	for _, plans := range []string{"uru", "qnq"} {
		fromTheModel(plans)
	}
}

func eachRerun(visit func(name string, start startCalls)) {
	rerunning := func(name string, start func(*testing.T, string) *sharedCalls) func(plans string) {
		return func(plans string) {
			visit(plans+name+", run again", func(t *testing.T) *sharedCalls {
				s := start(t, plans)
				s.agent.MaxReruns = 2
				return s
			})
		}
	}
	eachPair("xv", "adsxnrqu", rerunning("", leaveCalls))
	eachPair("adsnrqu", "xv", rerunning("", leaveCalls))
	eachPair("nu", "nu", rerunning(", from the model", makeCalls))
}

func eachPair(firsts, seconds string, visit func(plans string)) {
	for _, a := range firsts {
		for _, b := range seconds {
			visit(string([]rune{a, b}))
		}
	}
}

func TestIdenticalCallsAreSettledApartWhereverACrashCutsTheAnswer(t *testing.T) {
	cutAfterEachAppend(t, eachCase)
}

func TestIdenticalCallsAreRunAgainApartWhereverACrashCutsTheAnswer(t *testing.T) {
	cutAfterEachAppend(t, eachRerun)
}

func cutAfterEachAppend(t *testing.T, each func(func(name string, start startCalls))) {
	t.Helper()
	each(func(name string, start startCalls) {
		for crash := 0; ; crash++ {
			crashed := false
			t.Run(fmt.Sprintf("%s, cut off after %d appends", name, crash), func(t *testing.T) {
				s := start(t)
				s.store.during = func([]string) error {
					if len(s.store.batches) < crash {
						return nil
					}
					crashed = true
					return errFull
				}
				_ = s.first(t)
				s.check(t, s.open)
				s.store.during = nil
				s.finish(t, crashed)
			})
			if !crashed || t.Failed() {
				return
			}
		}
	})
}

func checkClosing(t *testing.T, branch []session.Entry, closing int) {
	t.Helper()
	outputs := map[string]string{}
	for i, e := range branch {
		switch data := e.Data.(type) {
		case session.Item:
			if _, ok := data.Item.(protocol.FunctionCall); ok {
				outputs[e.ID] = failedNever
			}
			if out, ok := data.Item.(protocol.FunctionCallOutput); ok && i >= len(branch)-closing && text(out) != outputs[data.Answers] {
				t.Errorf("call %q is closed with %s, want %q", data.Answers, text(out), outputs[data.Answers])
			}
		case session.ToolStart:
			outputs[data.Entry] = failedStart
		}
	}
}

func TestAFailedAnswerClosesOnlyTheCallsThatDoNotWait(t *testing.T) {
	eachCase(func(name string, start startCalls) {
		for at := 1; ; at++ {
			broke := false
			t.Run(fmt.Sprintf("%s, failed at append %d", name, at+1), func(t *testing.T) {
				s := start(t)
				s.store.during = func(batch []string) error {
					if len(s.store.batches) != at || broke || isEnd(batch) {
						return nil
					}
					broke = true
					return errFull
				}
				if err := s.first(t); !broke {
					return
				} else if !errors.Is(err, errFull) {
					t.Errorf("error = %v, want the store's", err)
				}
				last := s.store.batches[len(s.store.batches)-1]
				if len(s.store.batches) != at+1 || !endsIn(last) || slices.Contains(last, "tool_start") {
					t.Errorf("appends = %q, want the closing one last", s.store.batches)
				}
				left := s.check(t, s.waits)
				checkClosing(t, left.Branch(), len(last))
				if left.Unfinished() {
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
	waits := in.Session.Waiting().Suspended
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(new([]string), &suspend), lookup(&looked)),
	}.Resume(t.Context(), in, []agent.Decision{
		{Entry: waits[3].Entry, Approve: true}, {Entry: waits[1].Entry}, {Entry: waits[0].Entry, Approve: true}, {Entry: waits[2].Entry, Approve: true},
	}))
	want := map[string]string{waits[1].Entry: `{"error":"the person denied the call"}`, waits[2].Entry: "found", waits[3].Entry: "found"}
	if got := outputsByEntry(r); len(looked) != 2 || !maps.Equal(got, want) {
		t.Errorf("lookups %d, outputs %v, want the two approved, and %v", len(looked), got, want)
	}
	if left := in.Session.Waiting(); len(in.Session.Unanswered()) != 1 || len(left.Suspended) != 1 || left.Suspended[0].Call != first {
		t.Errorf("the session still waits on %+v, want the suspended call alone", left)
	}
}

func TestACrashInALiveTurnDoesNotLoseItsFinalTool(t *testing.T) {
	begin, reply, start, output := []string{"begin"}, []string{"item", "item", "item", "response"}, []string{"tool_start"}, []string{"item"}
	turn := [][]string{begin, reply, start, output, start, output, start, {"item", "end"}}
	for crash := range len(turn) + 1 {
		t.Run(fmt.Sprintf("cut off after %d appends", crash), func(t *testing.T) {
			client, reqs := serve(t,
				toolReply(t, call{"c1", "lookup", `{}`}, call{"c1", "submit", `{}`}, call{"c1", "lookup", `{}`}),
				toolReply(t, call{"c9", "submit", `{}`}),
			)
			s, w, in := watching(t, user("hi"))
			w.during = func([]string) error {
				if len(w.batches) < crash {
					return nil
				}
				return errFull
			}
			var looked, submitted []string
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(lookup(&looked), submit(&submitted))}
			r := collect(t, a.Run(t.Context(), in))
			checkBatches(t, w, append([][]string(nil), turn[:crash]...)...)
			checkEntry := func(id string) {
				t.Helper()
				for _, e := range in.Session.Branch() {
					item, _ := e.Data.(session.Item)
					if fc, ok := item.Item.(protocol.FunctionCall); ok && fc.CallID == id && fc.Name == "submit" && r.result.Final.Entry != e.ID {
						t.Errorf("final = %+v, want the entry %s", r.result.Final, e.ID)
					}
				}
			}
			if crash == len(turn) {
				checkFinal(t, r.result, "c1", "submitted")
				checkEntry("c1")
				return
			}
			w.during = nil
			in = openAnswer(t, s, in)
			if in.Session.Unfinished() != (crash > 0) {
				t.Errorf("unfinished = %v after %d appends", in.Session.Unfinished(), crash)
			}
			r = answered(t, a.Run(t.Context(), in))
			models, final, runs := 1, "c1", 1
			switch crash {
			case 1:
				models, final = 2, "c9"
			case 5:
				models, final, runs = 2, "c9", 2
			}
			checkFinal(t, r.result, final, "submitted")
			checkEntry(final)
			if len(reqs()) != models || len(submitted) != runs {
				t.Errorf("model calls %d, submits %d, want %d and %d", len(reqs()), len(submitted), models, runs)
			}
			if left := open(t, s, in.Session.ID()); left.Unfinished() || len(left.Unanswered()) != 0 {
				t.Errorf("the session is left unfinished %v with %+v, want it finished with no open call", left.Unfinished(), left.Unanswered())
			}
		})
	}
}

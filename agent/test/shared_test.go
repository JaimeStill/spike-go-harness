package agent_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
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
	cutWaits  = 'v'
	allowed   = 'n'
	refused   = 'r'
	asked     = 'q'
	suspends  = 'u'
	malformed = 'm'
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
	keys     map[string]string
	used     map[string]bool
	first    func(t *testing.T) error
}

func plan(args string) byte {
	if !strings.HasPrefix(args, "{") {
		return malformed
	}
	var made struct {
		Plan string `json:"plan"`
	}
	if err := json.Unmarshal([]byte(args), &made); err != nil {
		panic(err)
	}
	return made.Plan[0]
}

func sharing(t *testing.T, client *ai.Client) (*sharedCalls, agent.Answer) {
	t.Helper()
	sessions, w, in := watching(t, user("hi"))
	s := &sharedCalls{
		sessions: sessions, store: w, id: in.Session.ID(),
		runs: map[string]int{}, open: map[string]bool{}, waits: map[string]bool{}, entries: map[string]string{},
		keys: map[string]string{}, used: map[string]bool{},
	}
	s.agent = agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1,
		Trusted: sources(tool.Tool{Name: "work", Facts: tool.Facts{ReplaySafe: true}, Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
			args := string(c.Arguments)
			s.runs[args]++
			if key, cut := s.keys[args]; cut && c.RunKey != key || !cut && (c.RunKey == "" || s.used[c.RunKey]) {
				t.Errorf("run %d of call %s has the key %q, want %q, or a new one when that is empty", s.runs[args], args, c.RunKey, key)
			}
			s.keys[args], s.used[c.RunKey] = c.RunKey, true
			if p := plan(args); s.runs[args] == 1 && (p == resuspend || p == suspends || p == cutWaits) {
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
	return s, in
}

func leaveCalls(t *testing.T, plans, ids string) *sharedCalls {
	t.Helper()
	client, _ := serve(t, textReply(t, "never"))
	s, in := sharing(t, client)
	s.first = s.goOn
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
		case cutOff, cutWaits:
			key := "lost " + args
			s.keys[args], s.used[key] = key, true
			starts = append(starts, session.ToolStart{Entry: stored[0].ID, Arguments: []byte(args), RunKey: key})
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

func makeCalls(t *testing.T, plans, ids string) *sharedCalls {
	t.Helper()
	var calls []call
	for i := range plans {
		args := fmt.Sprintf(`{"call":%d,"plan":%q}`, i, plans[i:i+1])
		if plans[i] == malformed {
			args = fmt.Sprintf(`[%d]`, i)
		}
		calls = append(calls, call{ids[i : i+1], "work", args})
	}
	client, _ := serve(t, toolReply(t, calls...), textReply(t, "never"))
	s, in := sharing(t, client)
	in.Input = []protocol.Item{user("work")}
	in.Before = func(_ context.Context, call int) ([]protocol.Item, error) {
		if call > 1 {
			return nil, errSettled
		}
		return nil, nil
	}
	s.agent.MaxCalls = 2
	s.first = func(t *testing.T) error {
		t.Helper()
		return s.watch(t, s.agent.Run(t.Context(), in))
	}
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
	return s.watch(t, seq)
}

func (s *sharedCalls) watch(t *testing.T, seq events) error {
	t.Helper()
	return collect(t, handling(seq, func(e agent.Event) {
		switch e := e.(type) {
		case agent.Appended:
			s.follow(e.Entries)
		case agent.ToolResult:
			delete(s.open, e.Call.Arguments)
			delete(s.waits, e.Call.Arguments)
			if out := text(e.Output); s.agent.MaxReruns > 0 && strings.Contains(out, "interrupted") {
				t.Errorf("call %s is answered %s, want it run again", e.Call.Arguments, out)
			}
		}
	})).err
}

func (s *sharedCalls) follow(entries []session.Entry) {
	for _, e := range entries {
		switch data := e.Data.(type) {
		case session.Item:
			if fc, ok := data.Item.(protocol.FunctionCall); ok {
				s.open[fc.Arguments], s.entries[e.ID] = true, fc.Arguments
			}
		case session.ToolStart:
			delete(s.waits, s.entries[data.Entry])
		case session.Stop:
			for _, p := range data.Pending {
				s.waits[p.Call.Arguments] = true
				delete(s.keys, p.Call.Arguments)
			}
			for _, fc := range data.Suspended {
				s.waits[fc.Arguments] = true
				delete(s.keys, fc.Arguments)
			}
		}
	}
}

func (s *sharedCalls) check(t *testing.T, want map[string]bool) {
	t.Helper()
	reopened := open(t, s.sessions, s.id)
	got := map[string]bool{}
	for _, c := range reopened.Unanswered() {
		if (c.State == session.Waiting) != s.waits[c.Call.Arguments] {
			t.Errorf("call %s is %s, want it waiting %v", c.Call.Arguments, c.State, s.waits[c.Call.Arguments])
		}
		got[c.Call.Arguments] = true
	}
	if !maps.Equal(got, want) {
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
	s.check(t, nil)
	for args, runs := range s.runs {
		most := map[byte]int{approved: 1, allowed: 1, asked: 1, resuspend: 2, suspends: 2, cutWaits: 1}[plan(args)]
		if s.agent.MaxReruns > 0 {
			most++
			if p := plan(args); p == cutOff || p == cutWaits {
				most++
			}
		}
		if runs > most {
			t.Errorf("call %s ran %d times, want at most %d", args, runs, most)
		}
	}
}

func eachCase(visit func(name string, start func(*testing.T) *sharedCalls)) {
	eachPlan(func(plans, ids string) {
		visit(plans+" as "+ids, func(t *testing.T) *sharedCalls { return leaveCalls(t, plans, ids) })
	})
	eachReply(func(plans, ids string) {
		visit(plans+" as "+ids+", from the model", func(t *testing.T) *sharedCalls { return makeCalls(t, plans, ids) })
	})
}

func eachReply(visit func(plans, ids string)) {
	const all = "nrqum"
	for _, a := range all {
		for _, b := range all {
			visit(string([]rune{a, b}), "11")
			visit(string([]rune{a, b}), "12")
		}
	}
	for _, plans := range []string{"nqr", "qrn", "qnr", "urq", "uqr", "uru", "qur", "qmu", "rnn", "mqn", "qqr", "uur", "nnn"} {
		visit(plans, "111")
		visit(plans, "121")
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

func eachRerun(visit func(name string, start func(*testing.T) *sharedCalls)) {
	rerunning := func(name string, start func(*testing.T, string, string) *sharedCalls, plans, ids string) {
		visit(plans+" as "+ids+name+", run again", func(t *testing.T) *sharedCalls {
			s := start(t, plans, ids)
			s.agent.MaxReruns = 2
			return s
		})
	}
	for _, cut := range "xv" {
		for _, other := range "adsnrqu" {
			rerunning("", leaveCalls, string([]rune{cut, other}), "11")
			rerunning("", leaveCalls, string([]rune{other, cut}), "11")
		}
	}
	for _, plans := range []string{"sxd", "svd", "dvr", "avq", "uvr", "sda"} {
		rerunning("", leaveCalls, plans, "111")
		rerunning("", leaveCalls, plans, "121")
	}
	for _, plans := range []string{"nn", "nu", "un", "uu", "qn", "rn"} {
		rerunning(", from the model", makeCalls, plans, "11")
	}
}

func TestCallsThatShareAnIDAreSettledApartWhereverACrashCutsTheAnswer(t *testing.T) {
	cutAfterEachAppend(t, eachCase)
}

func TestCallsThatShareAnIDAreRunAgainApartWhereverACrashCutsTheAnswer(t *testing.T) {
	cutAfterEachAppend(t, eachRerun)
}

func cutAfterEachAppend(t *testing.T, each func(func(name string, start func(*testing.T) *sharedCalls))) {
	t.Helper()
	each(func(name string, start func(*testing.T) *sharedCalls) {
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
				s.finish(t)
			})
			if !crashed || t.Failed() {
				return
			}
		}
	})
}

func TestAFailedAnswerClosesOnlyTheCallsThatDoNotWait(t *testing.T) {
	eachCase(func(name string, start func(*testing.T) *sharedCalls) {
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
				if last := s.store.batches[len(s.store.batches)-1]; len(s.store.batches) != at+1 || !endsIn(last) || slices.Contains(last, "tool_start") {
					t.Errorf("appends = %q, want the closing one last", s.store.batches)
				}
				s.check(t, s.waits)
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

func TestAnOutputIsFollowedByAStopOnlyWhenAWaitingCallCouldTakeIt(t *testing.T) {
	client, _ := serve(t, toolReply(t,
		call{"c1", "wait", `{}`}, call{"c1", "lookup", `{}`}, call{"c1", "missing", `{}`}, call{"c2", "missing", `{}`}, call{"c3", "lookup", `{}`},
	))
	s, w, in := watching(t, user("hi"))
	suspend := true
	answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(new([]string), &suspend), lookup(new([]string))),
	}.Run(t.Context(), in))
	start, output := []string{"tool_start"}, []string{"item"}
	checkBatches(t, w,
		[]string{"begin"}, []string{"item", "item", "item", "item", "item", "response"},
		start, []string{"stop"}, start, output, []string{"item", "stop"}, output, start, []string{"item", "stop", "end"},
	)
	left := open(t, s, in.Session.ID()).Unanswered()
	if len(left) != 1 || left[0].Call.Name != "wait" || left[0].State != session.Waiting {
		t.Errorf("the session is left with %+v, want the suspended call waiting alone", left)
	}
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

func TestASuspendedCallIsNotStartedInPlaceOfAnIdenticalOne(t *testing.T) {
	twin := protocol.FunctionCall{CallID: "1", Name: "wait", Arguments: `{}`}
	other := protocol.FunctionCall{CallID: "1", Name: "lookup", Arguments: `{}`}
	client, _ := serve(t, textReply(t, "never"))
	s, _, in := watching(t, user("hi"))
	add(t, in.Session, session.Begin{})
	add(t, in.Session, data(twin, other, twin, twin)...)
	add(t, in.Session, session.Response{Call: 1}, suspending(twin, other))
	effects, runs := []policy.Effect{policy.Allow, policy.Deny, policy.Allow}, 0
	collect(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1,
		Trusted: sources(lookup(new([]string)), tool.Tool{Name: "wait", Run: func(context.Context, tool.Call) (tool.Result, error) {
			if runs++; runs == 1 {
				return tool.Result{}, tool.ErrSuspend
			}
			return tool.Text("waited"), nil
		}}),
		Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
			effect := effects[0]
			effects = effects[1:]
			return effect, nil
		}),
	}.Resume(t.Context(), in, []agent.Decision{{CallID: "1", Approve: true}, {CallID: "1"}}))
	if got := open(t, s, in.Session.ID()).Waiting(); len(effects) != 0 || !slices.Contains(got.Suspended, twin) {
		t.Errorf("the session waits on %+v with %d checks left to make, want the suspended call among them and none", got, len(effects))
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
			if crash == len(turn) {
				checkFinal(t, r.result, "c1", "submitted")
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
			if len(reqs()) != models || len(submitted) != runs {
				t.Errorf("model calls %d, submits %d, want %d and %d", len(reqs()), len(submitted), models, runs)
			}
			if left := open(t, s, in.Session.ID()); left.Unfinished() || len(left.Unanswered()) != 0 {
				t.Errorf("the session is left unfinished %v with %+v, want it finished with no open call", left.Unfinished(), left.Unanswered())
			}
		})
	}
}

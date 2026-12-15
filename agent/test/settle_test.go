package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	interrupted    = `{"error":"the call was interrupted and may have run"}`
	failedStart    = `{"error":"the call failed and may have run"}`
	failedNever    = `{"error":"the answer failed and the call didn't run"}`
	cancelledStart = `{"error":"the call was cancelled and may have run"}`
	cancelledNever = `{"error":"the answer was cancelled and the call didn't run"}`
)

type cut struct {
	sessions session.Sessions
	store    *watched
	in       agent.Answer
	entries  map[string]string
	history  int
}

func cutShort(t *testing.T, calls ...protocol.FunctionCall) cut {
	t.Helper()
	s, w, in := watching(t, user("hi"))
	c := cut{sessions: s, store: w, in: in, entries: map[string]string{}}
	add(t, in.Session, session.Begin{}, session.Item{Item: user("first")})
	for _, fc := range calls {
		stored, err := in.Session.Append(t.Context(), session.Item{Item: fc})
		if err != nil {
			t.Fatal(err)
		}
		c.entries[fc.CallID] = stored[0].ID
	}
	c.then(t, session.Response{Call: 1, Model: served})
	return c
}

func (c *cut) then(t *testing.T, data ...session.Data) {
	t.Helper()
	add(t, c.in.Session, data...)
	c.in = openAnswer(t, c.sessions, c.in)
	c.history, c.store.batches = len(c.in.Session.Branch()), nil
}

func (c *cut) started(id, args string) session.ToolStart {
	return session.ToolStart{Entry: c.entries[id], Arguments: jsontext.Value(args), RunKey: "lost"}
}

func made(id, name string) protocol.FunctionCall {
	return protocol.FunctionCall{CallID: id, Name: name, Arguments: `{}`}
}

func succeeding(id, text string) session.Item {
	return session.Item{Item: protocol.FunctionCallOutput{CallID: id, OutputParts: []protocol.ContentPart{protocol.InputText{Text: text}}}}
}

func TestAnUnfinishedSessionsCallsAreSettledBeforeItsInput(t *testing.T) {
	starts := 0
	methods := map[string]struct {
		start func(agent.Agent, agent.Answer) events
		waits bool
	}{
		"Run": {start: func(a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) }},
		"Await": {start: func(a agent.Agent, in agent.Answer) events {
			return a.Await(t.Context(), in, func(context.Context) error {
				starts++
				if left := in.Session.Unanswered(); len(left) != 0 {
					t.Errorf("as start is called the session holds %+v, want every call settled", left)
				}
				return nil
			})
		}},
		"Resume": {waits: true, start: func(a agent.Agent, in agent.Answer) events {
			return a.Resume(t.Context(), in, []agent.Decision{{Entry: entryOf(t, in.Session, "c0"), Note: "no"}})
		}},
	}
	for name, m := range methods {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			calls := []protocol.FunctionCall{made("c1", "fetch"), made("c2", "lookup"), made("c3", "missing")}
			if m.waits {
				calls = slices.Insert(calls, 0, made("c0", "fetch"))
			}
			c := cutShort(t, calls...)
			if m.waits {
				c.then(t, suspending(calls[0]))
			}
			c.then(t, c.started("c1", `{}`))
			c.in.Input = []protocol.Item{user("next")}
			var looked, fetched []string
			r := answered(t, m.start(agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked), fetch(&fetched, tool.Facts{ReplaySafe: true})),
			}, c.in))
			batches := [][]string{{"begin", "item"}, {"tool_start"}, {"item"}, {"item"}, {"item"}, {"item", "response", "end"}}
			want := []string{"start " + strings.ToLower(name) + " unfinished", "appended 2", "result c1", "appended 1", "result c2", "appended 1", "result c3", "turn 0"}
			if m.waits {
				batches = slices.Insert(batches, 1, []string{"item"})
				want = slices.Insert(want, 2, "result c0", "appended 1")
			}
			checkBatches(t, c.store, batches...)
			if got := kinds(r); !slices.Equal(got[:len(want)], want) || len(r.calls) != 0 || len(r.turns) != 2 {
				t.Errorf("events = %q, want %q first, no ToolCall, and two turns", got, want)
			}
			outs := outputs(r.turns[0])
			if outs["c1"] != interrupted || outs["c2"] != "found" || !strings.Contains(outs["c3"], "unknown tool") || len(looked) != 1 || len(fetched) != 0 {
				t.Errorf("outputs %v, lookups %d, fetches %d, want c1 interrupted, c2 run, and c3 refused", outs, len(looked), len(fetched))
			}
			if len(reqs()) != 1 || !slices.Equal(texts(r.turns[1].Input), []string{"next"}) {
				t.Errorf("model calls %d, input %q, want one with the new input", len(reqs()), texts(r.turns[1].Input))
			}
			checkAppended(t, c.sessions, c.in, r, c.history)
		})
	}
	if starts != 1 {
		t.Errorf("Await called start %d times, want once", starts)
	}
}

func TestASettledCallThatWaitsStopsTheAnswer(t *testing.T) {
	suspend := true
	asks := made("c1", "fetch")
	cases := map[string]struct {
		calls              []protocol.FunctionCall
		batches            [][]string
		pending, suspended int
	}{
		"asked":     {calls: []protocol.FunctionCall{asks}, batches: [][]string{{"begin", "stop", "end"}}, pending: 1},
		"suspended": {calls: []protocol.FunctionCall{made("c2", "wait")}, batches: [][]string{{"begin", "tool_start"}, {"stop", "end"}}, suspended: 1},
		"both, then one that runs": {
			calls:   []protocol.FunctionCall{asks, made("c2", "wait"), made("c3", "lookup")},
			batches: [][]string{{"begin", "stop"}, {"tool_start"}, {"stop"}, {"tool_start"}, {"item", "end"}}, pending: 1, suspended: 1,
		},
	}
	methods := map[string]func(agent.Agent, agent.Answer) events{
		"Run": func(a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) },
		"Await": func(a agent.Agent, in agent.Answer) events {
			return a.Await(t.Context(), in, func(context.Context) error {
				t.Error("start was called, want the answer stopped first")
				return nil
			})
		},
	}
	for name, c := range cases {
		for method, start := range methods {
			t.Run(method+" "+name, func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "never"))
				left := cutShort(t, c.calls...)
				left.in.Input = []protocol.Item{user("next")}
				r := answered(t, start(agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(
					fetch(new([]string), tool.Facts{}), waiting(new([]string), &suspend), lookup(new([]string)),
				)}, left.in))
				checkBatches(t, left.store, c.batches...)
				checkOneAnswer(t, left.sessions, left.in, left.history, session.Stopped)
				if len(reqs()) != 0 || len(r.result.Pending) != c.pending || len(r.result.Suspended) != c.suspended || r.result.Response != nil {
					t.Errorf("result %+v after %d model calls, want %d asked, %d suspended, and none", r.result, len(reqs()), c.pending, c.suspended)
				}
				if len(r.turns) != 1 || r.turns[0].Call != 0 || !reflect.DeepEqual(r.turns[0].Pending, r.result.Pending) {
					t.Errorf("turns = %+v, want one of call 0 with the asked calls", r.turns)
				}
				stopped := open(t, left.sessions, left.in.Session.ID())
				want := session.Stop{Pending: r.result.Pending, Suspended: r.result.Suspended}
				if got := stopped.Waiting(); !reflect.DeepEqual(got, want) {
					t.Errorf("the session waits on %+v, want %+v", got, want)
				}
			})
		}
	}
}

func TestAStopListsEveryCallThatWaitsByThen(t *testing.T) {
	suspended, unstarted := made("c1", "wait"), made("c1", "fetch")
	looks, asks := made("c2", "lookup"), made("c3", "fetch")
	approve := func(ids ...string) func(agent.Agent, agent.Answer) events {
		return func(a agent.Agent, in agent.Answer) events {
			return a.Resume(t.Context(), in, approving(t, in.Session, ids...))
		}
	}
	cases := map[string]struct {
		calls []protocol.FunctionCall
		stop  session.Stop
		start func(agent.Agent, agent.Answer) events
		lists []string
		left  string
	}{
		"as a turn's calls come to wait": {
			start: func(a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) },
			lists: []string{"pending c1", "pending c1, suspended c2", "pending c1 c4, suspended c2", "pending c1 c4, suspended c2 c5"},
			left:  "pending c1 c4, suspended c2 c5",
		},
		"ahead of a suspended call": {
			calls: []protocol.FunctionCall{suspended, looks}, stop: suspending(suspended, looks),
			start: approve("c1", "c2"), lists: []string{"suspended c1 c2"}, left: "suspended c1",
		},
		"ahead of an asked one": {
			calls: []protocol.FunctionCall{unstarted, asks}, stop: session.Stop{Pending: []session.Pending{{Call: asks, Arguments: jsontext.Value(`{}`)}}},
			start: approve("c3"), lists: []string{"pending c1 c3"}, left: "pending c1",
		},
	}
	listed := func(stop session.Stop) string {
		var lists []string
		for i, p := range stop.Pending {
			if i == 0 {
				lists = append(lists, "pending")
			}
			lists[len(lists)-1] += " " + p.Call.CallID
		}
		for i, c := range stop.Suspended {
			if i == 0 {
				lists = append(lists, "suspended")
			}
			lists[len(lists)-1] += " " + c.Call.CallID
		}
		return strings.Join(lists, ", ")
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t,
				call{"c1", "fetch", `{}`}, call{"c2", "wait", `{}`}, call{"c3", "lookup", `{}`}, call{"c4", "fetch", `{}`}, call{"c5", "wait", `{}`}, call{"c6", "lookup", `{}`},
			))
			s, _, in := watching(t, user("hi"))
			if c.calls != nil {
				left := cutShort(t, c.calls...)
				left.then(t, c.stop)
				s, in = left.sessions, left.in
			}
			suspend := true
			var lists []string
			answered(t, handling(c.start(agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(
				fetch(new([]string), tool.Facts{}), waiting(new([]string), &suspend), lookup(new([]string)),
			)}, in), func(e agent.Event) {
				appended, _ := e.(agent.Appended)
				for _, e := range appended.Entries {
					stop, ok := e.Data.(session.Stop)
					if !ok {
						continue
					}
					lists = append(lists, listed(stop))
					if got := open(t, s, in.Session.ID()).Waiting(); !reflect.DeepEqual(stop, got) {
						t.Errorf("the Stop is %+v, and the session waits on %+v, want the same", stop, got)
					}
				}
			}))
			if left := listed(open(t, s, in.Session.ID()).Waiting()); !slices.Equal(lists, c.lists) || left != c.left {
				t.Errorf("the Stops list %q and leave %q, want %q and %q", lists, left, c.lists, c.left)
			}
		})
	}
}

func TestAnUnfinishedSessionIsRefusedBeforeAnythingIsSettled(t *testing.T) {
	waits := made("c1", "lookup")
	run := func(a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) }
	await := func(a agent.Agent, in agent.Answer) events {
		return a.Await(t.Context(), in, func(context.Context) error { return errors.New("started") })
	}
	resume := func(ids ...string) func(agent.Agent, agent.Answer) events {
		return func(a agent.Agent, in agent.Answer) events {
			return a.Resume(t.Context(), in, approving(t, in.Session, ids...))
		}
	}
	cases := map[string]struct {
		start func(agent.Agent, agent.Answer) events
		waits bool
		want  error
	}{
		"a run while a call waits":             {run, true, agent.ErrPending},
		"an await while a call waits":          {await, true, agent.ErrPending},
		"a resume with no decision":            {resume(), true, agent.ErrDecisions},
		"a resume that decides another call":   {resume("c1", "c2"), true, agent.ErrDecisions},
		"a resume when nothing waits":          {resume(), false, agent.ErrNothingPending},
		"a resume of a call that doesn't wait": {resume("c2"), false, agent.ErrNothingPending},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			left := cutShort(t, waits, made("c2", "lookup"), made("c3", "lookup"))
			if c.waits {
				left.then(t, suspending(waits))
			}
			left.then(t, left.started("c2", `{}`))
			var looked []string
			r := collect(t, c.start(agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked))}, left.in))
			if !errors.Is(r.err, c.want) || len(r.events) != 0 || len(looked) != 0 || len(reqs()) != 0 {
				t.Errorf("error %v after %q, %d lookups, and %d model calls, want %v alone", r.err, kinds(r), len(looked), len(reqs()), c.want)
			}
			checkBatches(t, left.store)
			if !left.in.Session.Unfinished() {
				t.Error("the session is finished, want it left as it was")
			}
		})
	}
}

func TestOfTwoResumesAtOnceOneRunsTheCall(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	waits := made("c1", "lookup")
	s, w, in := watching(t, user("hi"), waits)
	add(t, in.Session, suspending(waits))
	other := openAnswer(t, s, in)
	approve := approving(t, in.Session, "c1")
	var looked []string
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked))}
	late := a
	late.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
		answered(t, a.Resume(t.Context(), other, approve))
		w.batches = nil
		return policy.Allow, nil
	})
	r := collect(t, late.Resume(t.Context(), in, approve))
	if !errors.Is(r.err, store.ErrConflict) || !slices.Equal(kinds(r), []string{"start resume", "answer failed"}) || len(r.events) != 2 || len(looked) != 1 {
		t.Errorf("error %v after %q and %d lookups, want ErrConflict after the start and the answer's end alone, and the other's one", r.err, kinds(r), len(looked))
	}
	checkBatches(t, w)
}

func TestAToolRunsOnlyOnceItsStartIsStored(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	first, second := made("c1", "look"), made("c2", "look")
	_, w, in := watching(t, user("hi"), first, second)
	add(t, in.Session, suspending(first, second))
	entries := in.Session.Unanswered()
	w.batches = nil
	ran := 0
	look := tool.Tool{Name: "look", Normalize: func(context.Context, jsontext.Value) (jsontext.Value, error) {
		return jsontext.Value(`{"normal":true}`), nil
	}, Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
		open := in.Session.Unanswered()[0]
		if open.Entry != entries[ran].Entry || open.State != session.CutOff || string(open.Arguments) != string(c.Arguments) || open.RunKey != c.RunKey {
			t.Errorf("as call %s runs the session holds %+v, want its start with %s and the key %q", c.ID, open, c.Arguments, c.RunKey)
		}
		ran++
		return tool.Text("looked"), nil
	}}
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(look)}.
		Resume(t.Context(), in, approving(t, in.Session, "c1", "c2")))
	checkBatches(t, w, []string{"begin", "tool_start"}, []string{"item"}, []string{"tool_start"}, []string{"item"}, []string{"item", "response", "end"})
	var keys []string
	for _, e := range r.stored {
		if start, ok := e.Data.(session.ToolStart); ok {
			keys = append(keys, start.RunKey)
		}
	}
	if ran != 2 || len(keys) != 2 || keys[0] == keys[1] {
		t.Errorf("%d runs with the keys %q, want two, each with a key of its own", ran, keys)
	}
}

func TestAnAnswerThatBreaksOffClosesItsCalls(t *testing.T) {
	const (
		secret           = "secret"
		breaksAt, breaks = "c2", "breaks"
	)
	boom := errors.New(secret)
	cases := map[string]struct {
		run            func(cancel func()) error
		decide         error
		leave          string
		outcome        session.Outcome
		started, never string
		raises         any
		fails          bool
	}{
		"a panic in a tool":       {run: func(func()) error { panic(boom) }, raises: boom, outcome: session.Failed, started: failedStart, never: failedNever},
		"Goexit in a tool":        {run: func(func()) error { runtime.Goexit(); return nil }, fails: true, outcome: session.Failed, started: failedStart, never: failedNever},
		"a policy error":          {decide: boom, fails: true, outcome: session.Failed, started: failedNever, never: failedNever},
		"a cancel, and a failure": {run: func(cancel func()) error { cancel(); return boom }, fails: true, outcome: session.Cancelled, started: cancelledStart, never: cancelledNever},
		"a panic as it's cancelled": {
			run: func(cancel func()) error { cancel(); panic(boom) }, raises: boom, outcome: session.Cancelled, started: cancelledStart, never: cancelledNever,
		},
		"a break before its call": {leave: "result c1", outcome: session.Cancelled, started: cancelledNever, never: cancelledNever},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			first, last := made("c0", "wait"), made("c9", "lookup")
			left := cutShort(t, first, made("c1", "lookup"), made(breaksAt, breaks), made("c3", "lookup"), last)
			left.then(t, suspending(first, last))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			suspend := true
			a := agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1,
				Trusted: sources(lookup(new([]string)), waiting(new([]string), &suspend), tool.Tool{
					Name: breaks, Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("ran"), c.run(cancel) },
				}),
				Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
					if pc.Tool == breaks {
						return policy.Allow, c.decide
					}
					return policy.Allow, nil
				}),
			}
			r, raised := raising(t, leavingAt(c.leave, a.Resume(ctx, left.in, approving(t, left.in.Session, "c0", "c9"))))
			if raised != c.raises || (r.err != nil) != c.fails {
				t.Errorf("raised %v, error %v, want %v and an error %v", raised, r.err, c.raises, c.fails)
			}
			checkOneAnswer(t, left.sessions, left.in, left.history, c.outcome)
			if got := left.store.batches[len(left.store.batches)-1]; !slices.Equal(got, []string{"item", "item", "end"}) {
				t.Errorf("the last append = %q, want two outputs and the End", got)
			}
			var outs []string
			for _, d := range added(t, left.sessions, left.in, left.history) {
				if item, ok := d.(session.Item); ok {
					out := item.Item.(protocol.FunctionCallOutput)
					outs = append(outs, out.CallID+" "+text(out))
				}
			}
			if want := []string{"c1 found", "c2 " + c.started, "c3 " + c.never}; !slices.Equal(outs, want) {
				t.Errorf("outputs = %q, want %q", outs, want)
			}
			if len(r.results) != 1 || len(r.turns) != 0 || len(reqs()) != 0 {
				t.Errorf("results %d, turns %d, model calls %d, want c1's result alone", len(r.results), len(r.turns), len(reqs()))
			}
			yielded := 0
			if c.outcome == session.Failed {
				yielded = 1
			}
			if endsStored(r) != yielded {
				t.Errorf("%d Ends yielded, want %d", endsStored(r), yielded)
			}
			if got := open(t, left.sessions, left.in.Session.ID()); !reflect.DeepEqual(got.Waiting(), named(got, suspending(first, last))) || len(got.Unanswered()) != 2 {
				t.Errorf("the session is left with %+v, want c0 and c9 waiting alone", got.Unanswered())
			}
		})
	}
}

func TestAnAnswerThatBreaksOffAtTheFirstCallItSettlesClosesItsCalls(t *testing.T) {
	boom := errors.New("secret")
	closes := []string{"begin", "item", "item", "end"}
	full := func([]string) error { return errFull }
	cases := map[string]struct {
		decide func(cancel func(), s *session.Session) error
		during func(batch []string) error
		want   []error
		raises any
		cancel bool
		stores [][]string
	}{
		"a policy error": {decide: func(func(), *session.Session) error { return boom }, want: []error{boom}, stores: [][]string{closes}},
		"a panic":        {decide: func(func(), *session.Session) error { panic(boom) }, raises: boom, stores: [][]string{closes}},
		"Goexit":         {decide: func(func(), *session.Session) error { runtime.Goexit(); return nil }, stores: [][]string{closes}},
		"a cancel": {
			decide: func(cancel func(), _ *session.Session) error { cancel(); return nil }, want: []error{context.Canceled}, cancel: true, stores: [][]string{closes},
		},
		"a panic as it's cancelled": {
			decide: func(cancel func(), _ *session.Session) error { cancel(); panic(boom) }, raises: boom, cancel: true, stores: [][]string{closes},
		},
		"a first append that fails": {
			during: func(batch []string) error {
				if endsIn(batch) {
					return nil
				}
				return errFull
			},
			want: []error{errFull}, stores: [][]string{closes},
		},
		"a closing append that fails too": {decide: func(func(), *session.Session) error { return boom }, during: full, want: []error{boom, errFull}},
		"a panic, and a closing append that fails": {
			decide: func(func(), *session.Session) error { panic(boom) }, during: full, raises: boom,
		},
		"a failure after another's change": {
			decide: func(_ func(), theirs *session.Session) error { add(t, theirs, data(user("theirs"))...); return boom },
			want:   []error{boom, store.ErrConflict}, stores: [][]string{{"item"}},
		},
		"a conflict": {
			decide: func(_ func(), theirs *session.Session) error { add(t, theirs, data(user("theirs"))...); return nil },
			during: func(batch []string) error {
				if endsIn(batch) {
					t.Error("the answer tried to store its End after the conflict")
				}
				return nil
			},
			want: []error{store.ErrConflict}, stores: [][]string{{"item"}},
		},
	}
	methods := map[string]func(context.Context, agent.Agent, agent.Answer) events{
		"Run": func(ctx context.Context, a agent.Agent, in agent.Answer) events { return a.Run(ctx, in) },
		"Await": func(ctx context.Context, a agent.Agent, in agent.Answer) events {
			return a.Await(ctx, in, func(context.Context) error { return nil })
		},
		"Resume": func(ctx context.Context, a agent.Agent, in agent.Answer) events {
			return a.Resume(ctx, in, approving(t, in.Session, "c0"))
		},
	}
	for method, start := range methods {
		for name, c := range cases {
			t.Run(method+", "+name, func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "Done."))
				calls := []protocol.FunctionCall{made("c1", "lookup"), made("c2", "lookup")}
				waits := session.Stop{}
				if method == "Resume" {
					calls = slices.Insert(calls, 0, made("c0", "lookup"))
					waits = suspending(calls[0])
				}
				left := cutShort(t, calls...)
				if method == "Resume" {
					left.then(t, waits)
				}
				left.then(t, left.started("c2", `{}`))
				left.in.Input = []protocol.Item{user("next")}
				theirs := open(t, left.sessions, left.in.Session.ID())
				left.store.during = c.during
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var looked []string
				a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked))}
				breaking := a
				breaking.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
					if c.decide == nil {
						return policy.Allow, nil
					}
					return policy.Allow, c.decide(cancel, theirs)
				})
				r, raised := raising(t, start(ctx, breaking, left.in))
				if raised != c.raises || (r.err != nil) != (c.raises == nil) {
					t.Errorf("raised %v, error %v, want %v or an error", raised, r.err, c.raises)
				}
				for _, want := range c.want {
					if !errors.Is(r.err, want) {
						t.Errorf("error = %v, want it to match %v", r.err, want)
					}
				}
				checkBatches(t, left.store, c.stores...)
				closed := len(c.stores) == 1 && slices.Equal(c.stores[0], closes)
				yielded := []string{"start " + strings.ToLower(method) + " unfinished"}
				if closed && !c.cancel {
					yielded = append(yielded, "appended 4")
				}
				switch {
				case c.raises != nil:
				case c.cancel:
					yielded = append(yielded, "answer cancelled")
				default:
					yielded = append(yielded, "answer failed")
				}
				if got := kinds(r); !slices.Equal(got, yielded) || len(looked) != 0 || len(reqs()) != 0 {
					t.Errorf("events %q, %d lookups, %d model calls, want %q and none", got, len(looked), len(reqs()), yielded)
				}
				if !closed {
					if reopened := open(t, left.sessions, left.in.Session.ID()); !reopened.Unfinished() || len(reopened.Unanswered()) != len(calls) {
						t.Errorf("unfinished %v with %q open, want the session's calls as they were", reopened.Unfinished(), openStates(reopened))
					}
					return
				}
				outcome, never, started := session.Failed, failedNever, failedStart
				if c.cancel {
					outcome, never, started = session.Cancelled, cancelledNever, cancelledStart
				}
				checkOneAnswer(t, left.sessions, left.in, left.history, outcome)
				var outs []string
				for _, d := range added(t, left.sessions, left.in, left.history) {
					if item, ok := d.(session.Item); ok {
						outs = append(outs, text(item.Item.(protocol.FunctionCallOutput)))
					}
				}
				if !slices.Equal(outs, []string{never, started}) {
					t.Errorf("outputs = %q, want %q", outs, []string{never, started})
				}
				reopened := open(t, left.sessions, left.in.Session.ID())
				if got := reopened.Waiting(); !reflect.DeepEqual(got, named(reopened, waits)) || len(reopened.Unanswered()) != len(waits.Suspended) {
					t.Errorf("the session is left with %q open, want only what waited", openStates(reopened))
				}
				if method == "Resume" {
					return
				}
				left.store.during = nil
				answered(t, a.Run(t.Context(), agent.Answer{Session: reopened, Input: []protocol.Item{user("next")}}))
				if len(looked) != 0 || lastText(reqs()[0]) != "next" {
					t.Errorf("the next answer looked up %d times and sent %q last, want none, and the new input", len(looked), lastText(reqs()[0]))
				}
			})
		}
	}
}

func TestAnAnswerThatEndsWithNothingSettledOrToCloseStoresNothing(t *testing.T) {
	boom := errors.New("boom")
	looks := made("c1", "lookup")
	run := func(ctx context.Context, a agent.Agent, in agent.Answer) events { return a.Run(ctx, in) }
	resume := func(ctx context.Context, a agent.Agent, in agent.Answer) events {
		return a.Resume(ctx, in, approving(t, in.Session, "c1"))
	}
	deciding := func(decide func(cancel func()) error) func(*agent.Agent, *cut, func()) {
		return func(a *agent.Agent, _ *cut, cancel func()) {
			a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return policy.Allow, decide(cancel) })
		}
	}
	reading := func(read func(cancel func()) error) func(*agent.Agent, *cut, func()) {
		return func(a *agent.Agent, _ *cut, cancel func()) {
			a.Trusted = append(a.Trusted, source(func(context.Context) ([]tool.Tool, error) { return nil, read(cancel) }))
		}
	}
	cases := map[string]struct {
		start  func(context.Context, agent.Agent, agent.Answer) events
		began  string
		waits  bool
		adjust func(*agent.Agent, *cut, func())
		want   error
		raises any
	}{
		"a source that can't be read":        {start: run, began: "start run unfinished", adjust: reading(func(func()) error { return boom }), want: boom},
		"a source that panics":               {start: run, began: "start run unfinished", adjust: reading(func(func()) error { panic(boom) }), raises: boom},
		"a cancel before it starts":          {start: run, adjust: func(_ *agent.Agent, _ *cut, cancel func()) { cancel() }, want: context.Canceled},
		"a cancel as its sources are read":   {start: run, began: "start run unfinished", adjust: reading(func(cancel func()) error { cancel(); return nil }), want: context.Canceled},
		"a cancel as the session is checked": {start: run, began: "start run unfinished", adjust: func(_ *agent.Agent, c *cut, cancel func()) { c.store.confirm = cancel }, want: context.Canceled},
		"a session that is out of date": {start: run, began: "start run unfinished", want: store.ErrConflict, adjust: func(_ *agent.Agent, c *cut, _ func()) {
			add(t, open(t, c.sessions, c.in.Session.ID()), data(user("theirs"))...)
			c.store.batches = nil
		}},
		"a policy error when every call waits": {start: resume, began: "start resume unfinished", waits: true, adjust: deciding(func(func()) error { return boom }), want: boom},
		"a panic when every call waits":        {start: resume, began: "start resume unfinished", waits: true, adjust: deciding(func(func()) error { panic(boom) }), raises: boom},
		"a cancel when every call waits":       {start: resume, began: "start resume unfinished", waits: true, adjust: deciding(func(cancel func()) error { cancel(); return nil }), want: context.Canceled},
		"a failed append when every call waits": {start: resume, began: "start resume unfinished", waits: true, want: errFull, adjust: func(_ *agent.Agent, c *cut, _ func()) {
			c.store.during = func(batch []string) error {
				if endsIn(batch) {
					return nil
				}
				return errFull
			}
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "never"))
			left := cutShort(t, looks)
			if c.waits {
				left.then(t, suspending(looks))
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(new([]string)))}
			c.adjust(&a, &left, cancel)
			states := openStates(left.in.Session)
			r, raised := raising(t, c.start(ctx, a, left.in))
			var began []string
			if c.began != "" {
				began = []string{c.began}
				switch {
				case c.raises != nil:
				case ctx.Err() != nil:
					began = append(began, "answer cancelled")
				default:
					began = append(began, "answer failed")
				}
			}
			if raised != c.raises || !errors.Is(r.err, c.want) || !slices.Equal(kinds(r), began) || len(r.events) != len(began) {
				t.Errorf("raised %v, error %v after %q, want %v or %v after %q alone", raised, r.err, kinds(r), c.raises, c.want, began)
			}
			checkBatches(t, left.store)
			if !left.in.Session.Unfinished() || !slices.Equal(openStates(left.in.Session), states) {
				t.Errorf("unfinished %v with %q open, want the session as it was", left.in.Session.Unfinished(), openStates(left.in.Session))
			}
		})
	}
}

func TestWhatAToolDidIsStoredThoughTheAnswerWasCancelled(t *testing.T) {
	cases := map[string]struct {
		failure error
		final   string
		batches [][]string
		waits   session.Stop
	}{
		"a result":              {batches: [][]string{{"begin", "tool_start"}, {"item"}, {"item", "end"}}},
		"the final tool's":      {final: "slow", batches: [][]string{{"begin", "tool_start"}, {"item"}, {"item", "end"}}},
		"a suspension":          {failure: tool.ErrSuspend, batches: [][]string{{"begin", "tool_start"}, {"stop"}, {"item", "end"}}, waits: suspending(made("c1", "slow"))},
		"an error, as a cancel": {failure: context.Canceled, batches: [][]string{{"begin", "tool_start"}, {"item", "item", "end"}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "never"))
			left := cutShort(t, made("c1", "slow"), made("c2", "lookup"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			slow := tool.Tool{Name: "slow", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
				cancel()
				return tool.Text("slowly"), c.failure
			}}
			r := collect(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, FinalTool: c.final, Trusted: sources(slow, lookup(new([]string))),
			}.Run(ctx, left.in))
			if !errors.Is(r.err, context.Canceled) || !slices.Equal(kinds(r), []string{"start run unfinished", "appended 2", "answer cancelled"}) {
				t.Errorf("error %v after %q, want the cancel after the answer's start, the settling's start, and the answer's end alone", r.err, kinds(r))
			}
			checkBatches(t, left.store, c.batches...)
			checkOneAnswer(t, left.sessions, left.in, left.history, session.Cancelled)
			if got := left.in.Session.Waiting(); !reflect.DeepEqual(got, named(left.in.Session, c.waits)) {
				t.Errorf("the session waits on %+v, want %+v", got, c.waits)
			}
			if c.failure != nil {
				return
			}
			want := succeeding("c1", "slowly")
			want.Answers = left.entries["c1"]
			if out := added(t, left.sessions, left.in, left.history)[2]; !reflect.DeepEqual(out, session.Data(want)) {
				t.Errorf("stored %+v, want the tool's result", out)
			}
		})
	}
}

func TestACancelAsTheLastCallRunsLeavesTheAnswerCancelled(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	left := cutShort(t, made("c1", "submit"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	last := submit(new([]string))
	run := last.Run
	last.Run = func(ctx context.Context, c tool.Call) (tool.Result, error) {
		cancel()
		return run(ctx, c)
	}
	r := collect(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(last),
		Policy: policy.Rules{{Tool: "submit", Effect: policy.Allow}},
	}.Run(ctx, left.in))
	if !errors.Is(r.err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", r.err)
	}
	checkBatches(t, left.store, []string{"begin", "tool_start"}, []string{"item"}, []string{"end"})
	checkOneAnswer(t, left.sessions, left.in, left.history, session.Cancelled)
}

func TestAClosingIsNotStoredAfterAnAppendThatLanded(t *testing.T) {
	for _, lands := range []string{"tool_start", "item"} {
		t.Run(lands, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "never"))
			left := cutShort(t, made("c1", "missing"), made("c2", "lookup"), made("c3", "lookup"))
			left.store.after = func(batch []string) error {
				if len(batch) == 1 && batch[0] == lands {
					return errFull
				}
				return nil
			}
			var looked []string
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked))}.Run(t.Context(), left.in))
			if !errors.Is(r.err, errFull) || !errors.Is(r.err, store.ErrConflict) {
				t.Errorf("error = %v, want the store's and the conflict", r.err)
			}
			want := [][]string{{"begin", "item"}, {"tool_start"}, {"item"}}
			if lands == "tool_start" {
				want = want[:2]
			}
			checkBatches(t, left.store, want...)
			if len(looked) != len(want)-2 || !open(t, left.sessions, left.in.Session.ID()).Unfinished() {
				t.Errorf("%d lookups, want %d and the session unfinished", len(looked), len(want)-2)
			}
		})
	}
}

func TestAnUnfinishedSessionEndsAtTheFinalToolThatHadSucceeded(t *testing.T) {
	submits, looks := made("c1", "submit"), made("c2", "lookup")
	run := func(a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) }
	await := func(a agent.Agent, in agent.Answer) events {
		return a.Await(t.Context(), in, func(context.Context) error { return nil })
	}
	awaitItems := func(a agent.Agent, in agent.Answer) events {
		return a.Await(t.Context(), in, starting("child", func(context.Context) []protocol.Item { return []protocol.Item{user("result")} }))
	}
	resume := func(a agent.Agent, in agent.Answer) events {
		return a.Resume(t.Context(), in, approving(t, in.Session, "c2"))
	}
	next := []protocol.Item{user("next")}
	refusal := session.Item{Item: protocol.FunctionCallOutput{CallID: "c1", Output: `{"error":"no"}`}}
	starts := func(id string) session.Data { return session.ToolStart{Entry: id} }
	done, empty := succeeding("c1", "submitted"), session.Item{Item: protocol.FunctionCallOutput{CallID: "c1"}}
	found := succeeding("c2", "found")
	begin, cancelled := session.Begin{}, session.End{Outcome: session.Cancelled}
	cases := map[string]struct {
		left   []session.Data
		start  func(agent.Agent, agent.Answer) events
		input  []protocol.Item
		before []protocol.Item
		calls  []protocol.FunctionCall
		output string
		models int
		end    []string
	}{
		"with nothing to settle": {left: []session.Data{starts("c1"), done, starts("c2"), found}, start: run, output: "submitted", end: []string{"begin", "end"}},
		"with an empty result":   {left: []session.Data{starts("c1"), empty, starts("c2"), found}, start: run, end: []string{"begin", "end"}},
		"with a second success since": {
			calls: []protocol.FunctionCall{submits, made("c2", "submit")}, left: []session.Data{starts("c1"), done, starts("c2"), succeeding("c2", "again")},
			start: run, output: "submitted", end: []string{"begin", "end"},
		},
		"in an await":                           {left: []session.Data{starts("c1"), done, starts("c2"), found}, start: await, output: "submitted", end: []string{"begin", "end"}},
		"with a call to settle":                 {left: []session.Data{starts("c1"), done}, start: run, output: "submitted", end: []string{"item", "end"}},
		"with a call to settle, and input":      {left: []session.Data{starts("c1"), done}, start: run, input: next, output: "submitted", end: []string{"item", "end"}},
		"with a call to settle, in an await":    {left: []session.Data{starts("c1"), done}, start: awaitItems, output: "submitted", end: []string{"item", "end"}},
		"with a call to resume since":           {left: []session.Data{suspending(looks), starts("c1"), done}, start: resume, output: "submitted", end: []string{"item", "end"}},
		"but not past new input":                {left: []session.Data{starts("c1"), done, starts("c2"), found}, start: run, input: next, models: 1},
		"but not past a hook's":                 {left: []session.Data{starts("c1"), done, starts("c2"), found}, start: run, before: next, models: 1},
		"but not past a task's":                 {left: []session.Data{starts("c1"), done, starts("c2"), found}, start: awaitItems, models: 1},
		"but not when it had failed":            {left: []session.Data{starts("c1"), refusal, starts("c2"), found}, start: run, models: 1},
		"but not before the last Stop":          {left: []session.Data{starts("c1"), done, suspending(looks)}, start: resume, models: 1},
		"but not before another answer's input": {left: []session.Data{starts("c1"), done, starts("c2"), found, session.End{Outcome: session.Finished}, begin, session.Item{Item: user("more")}}, start: run, models: 1},
		"but not after the answer it succeeded in was cancelled": {
			left: []session.Data{suspending(looks), starts("c1"), done, cancelled, begin}, start: resume, models: 1,
		},
		"but not after another answer's model call": {left: []session.Data{starts("c1"), done, starts("c2"), found, session.Begin{}}, start: run, models: 1},
		"but not for another call with its id": {
			calls: []protocol.FunctionCall{submits, made("c1", "lookup")}, left: []session.Data{refusal, starts("c1"), succeeding("c1", "found")}, start: run, models: 1,
		},
		"once it was run again": {left: []session.Data{starts("c1"), starts("c1"), done}, start: run, output: "submitted", end: []string{"item", "end"}},
		"once it was approved after it was suspended": {
			left:  []session.Data{starts("c1"), suspending(submits, looks), session.End{Outcome: session.Stopped}, begin, starts("c1"), done},
			start: resume, output: "submitted", end: []string{"item", "end"},
		},
		"but not for a host's own output of a call that never started":      {left: []session.Data{done, starts("c2"), found}, start: run, models: 1},
		"but not for a host's own output of another call as it was cut off": {left: []session.Data{starts("c1"), found}, start: run, models: 1},
		"but not for a host's own output of a suspended call": {
			left: []session.Data{starts("c1"), suspending(submits), done, starts("c2"), found}, start: run, models: 1,
		},
		"but not after a cancelled answer, when the next was cut off in another call": {
			left: []session.Data{suspending(looks), starts("c1"), done, cancelled, begin, starts("c2")}, start: run, models: 1,
		},
		"but not after an answer that closed it, when the next was cut off in another call": {
			left: []session.Data{
				suspending(looks), starts("c1"), session.Item{Item: protocol.FunctionCallOutput{CallID: "c1", Output: cancelledStart}}, cancelled, begin, starts("c2"),
			},
			start: run, models: 1,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c5", "submit", `{}`}))
			calls := c.calls
			if calls == nil {
				calls = []protocol.FunctionCall{submits, looks}
			}
			left := cutShort(t, calls...)
			for _, d := range c.left {
				if start, ok := d.(session.ToolStart); ok {
					d = left.started(start.Entry, `{}`)
				}
				left.then(t, d)
			}
			left.in.Input = c.input
			var submitted []string
			r := answered(t, c.start(agent.Agent{
				Hooks:  beforeModel(func(context.Context, int) ([]protocol.Item, error) { return c.before, nil }),
				Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submit(&submitted), lookup(new([]string))),
			}, left.in))
			if len(reqs()) != c.models || len(submitted) != c.models {
				t.Errorf("model calls %d, submits %d, want %d of each", len(reqs()), len(submitted), c.models)
			}
			if c.models > 0 {
				checkFinal(t, r.result, "c5", "submitted")
				return
			}
			checkFinal(t, r.result, "c1", c.output)
			if got := left.store.batches[len(left.store.batches)-1]; !slices.Equal(got, c.end) {
				t.Errorf("the last append = %q, want %q", got, c.end)
			}
			checkOneAnswer(t, left.sessions, left.in, left.history, session.Finished)
		})
	}
}

func TestAResumeEndsAtAFinalToolThatSucceededAfterTheLastStopWithATaskRunning(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "fetch", `{}`}, call{"c2", "submit", `{}`}))
	s, w, in := watching(t, user("hi"))
	before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
		return nil, task.Start(ctx, "child", until(nil))
	}
	w.during = func(batch []string) error {
		if endsIn(batch) {
			return errFull
		}
		return nil
	}
	ctx, die := context.WithCancel(t.Context())
	defer die()
	var fetched, submitted []string
	a := agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(fetch(&fetched, tool.Facts{}), submit(&submitted))}
	collect(t, handling(a.Run(ctx, in), func(e agent.Event) {
		if _, ok := e.(agent.TurnEnd); ok {
			die()
		}
	}))
	checkBatches(t, w, []string{"begin"}, []string{"item", "item", "response"}, []string{"stop"}, []string{"tool_start"}, []string{"item"})
	w.during, w.batches = nil, nil
	in = openAnswer(t, s, agent.Answer{Session: in.Session})
	if got := openStates(in.Session); !in.Session.Unfinished() || !slices.Equal(got, []string{"fetch waiting"}) {
		t.Fatalf("unfinished %v with %q open, want the asked call alone", in.Session.Unfinished(), got)
	}
	history := len(in.Session.Branch())
	r := answered(t, a.Resume(t.Context(), in, approveAll(in.Session)))
	checkFinal(t, r.result, "c2", "submitted")
	if len(fetched) != 1 || len(submitted) != 1 || len(reqs()) != 1 {
		t.Errorf("%d fetches, %d submits, %d model calls, want one of each", len(fetched), len(submitted), len(reqs()))
	}
	checkBatches(t, w, []string{"begin", "tool_start"}, []string{"item", "end"})
	checkOneAnswer(t, s, in, history, session.Finished)
}

func TestTheFinalToolIsFoundByItsStartWhenCallsShareAnID(t *testing.T) {
	looks := protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`}
	first := protocol.FunctionCall{CallID: "c1", Name: "submit", Arguments: `{"n":1}`}
	second := protocol.FunctionCall{CallID: "c1", Name: "submit", Arguments: `{"n":2}`}
	ok := succeeding("c1", "submitted")
	no := session.Item{Item: protocol.FunctionCallOutput{CallID: "c1", Output: `{"error":"no"}`}}
	cases := map[string]struct {
		calls   [2]protocol.FunctionCall
		outputs [2]session.Data
		final   *protocol.FunctionCall
	}{
		"the final call succeeded":       {calls: [2]protocol.FunctionCall{looks, first}, outputs: [2]session.Data{no, ok}, final: &first},
		"the other succeeded":            {calls: [2]protocol.FunctionCall{looks, first}, outputs: [2]session.Data{ok, no}},
		"the first of two succeeded":     {calls: [2]protocol.FunctionCall{first, second}, outputs: [2]session.Data{ok, no}, final: &first},
		"the second of two succeeded":    {calls: [2]protocol.FunctionCall{first, second}, outputs: [2]session.Data{no, ok}, final: &second},
		"both of two final calls failed": {calls: [2]protocol.FunctionCall{first, second}, outputs: [2]session.Data{no, no}},
	}
	for name, c := range cases {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, started in reverse %v", name, reversed), func(t *testing.T) {
				client, reqs := serve(t, toolReply(t, call{"c5", "submit", `{}`}))
				_, _, in := watching(t, user("hi"))
				stored, err := in.Session.Append(t.Context(), session.Begin{}, session.Item{Item: c.calls[0]}, session.Item{Item: c.calls[1]}, session.Response{Call: 1})
				if err != nil {
					t.Fatal(err)
				}
				order := []int{0, 1}
				if reversed {
					slices.Reverse(order)
				}
				for _, i := range order {
					add(t, in.Session, session.ToolStart{Entry: stored[1+i].ID, Arguments: jsontext.Value(`{}`), RunKey: "lost"}, c.outputs[i])
				}
				r := answered(t, agent.Agent{
					Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submit(new([]string)), lookup(new([]string))),
				}.Run(t.Context(), in))
				if c.final == nil {
					checkFinal(t, r.result, "c5", "submitted")
				} else if checkFinal(t, r.result, "c1", "submitted"); r.result.Final.Call != *c.final ||
					r.result.Final.Entry != stored[1+slices.Index(c.calls[:], *c.final)].ID {
					t.Errorf("final = %+v, want %+v by its entry in %+v", r.result.Final, *c.final, stored)
				}
				if called := len(reqs()) == 1; called != (c.final == nil) {
					t.Errorf("model calls = %d, want one only when no final call had succeeded", len(reqs()))
				}
			})
		}
	}
}

func TestAnOutputThatNamesAnotherCallIsNotTheFinalTools(t *testing.T) {
	for name, names := range map[string]int{"the final call": 0, "another with its id": 1} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c5", "submit", `{}`}))
			left := cutShort(t, made("c1", "submit"), made("c1", "lookup"))
			calls := left.in.Session.Unanswered()
			output := succeeding("c1", "submitted")
			output.Answers = calls[names].Entry
			left.then(t, session.ToolStart{Entry: calls[0].Entry, Arguments: jsontext.Value(`{}`), RunKey: "lost"}, output)
			r := answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submit(new([]string)), lookup(new([]string))),
			}.Run(t.Context(), left.in))
			if len(reqs()) != names {
				t.Errorf("model calls = %d, want %d", len(reqs()), names)
			}
			checkFinal(t, r.result, []string{"c1", "c5"}[names], "submitted")
		})
	}
}

func TestAnAwaitThatSettledCallsCallsTheModelAtOnce(t *testing.T) {
	boom := errors.New("boom")
	settled, reply, last := [][]string{{"begin", "tool_start"}, {"item"}}, []string{"item", "response"}, []string{"item", "response", "end"}
	cases := map[string]struct {
		tasks   bool
		failure error
		input   []protocol.Item
		batches [][]string
		sent    [][]string
	}{
		"with no task": {batches: [][]string{last}, sent: [][]string{{"hi", "first", "", "found"}}},
		"with input":   {input: []protocol.Item{user("next")}, batches: [][]string{{"item"}, last}, sent: [][]string{{"hi", "first", "", "found", "next"}}},
		"with a task that runs on": {
			tasks: true, input: []protocol.Item{user("next")}, batches: [][]string{{"item"}, reply, {"item"}, last},
			sent: [][]string{{"hi", "first", "", "found", "next"}, {"hi", "first", "", "found", "next", "Read.", "result"}},
		},
		"unless start fails": {failure: boom, batches: [][]string{{"end"}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Read."), textReply(t, "Done."))
			left := cutShort(t, made("c1", "lookup"))
			left.in.Input = c.input
			release := make(chan struct{})
			r := collect(t, handling(agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)))}.
				Await(t.Context(), left.in, func(ctx context.Context) error {
					checkBatches(t, left.store, settled...)
					if len(reqs()) != 0 {
						t.Error("the model was called before start")
					}
					if c.tasks {
						return task.Start(ctx, "child", until(release, user("result")))
					}
					return c.failure
				}), func(e agent.Event) {
				if _, ok := e.(agent.Waiting); ok {
					close(release)
				}
			}))
			if !errors.Is(r.err, c.failure) {
				t.Errorf("error = %v, want %v", r.err, c.failure)
			}
			checkBatches(t, left.store, slices.Concat(settled, c.batches)...)
			var sent [][]string
			for _, req := range reqs() {
				var texts []string
				for _, m := range req.Messages {
					texts = append(texts, m.Text)
				}
				sent = append(sent, texts)
			}
			if !reflect.DeepEqual(sent, c.sent) || (r.result.Response != nil) != (c.failure == nil) {
				t.Errorf("sent %q and answered %+v, want %q and its last reply", sent, r.result, c.sent)
			}
			if c.failure != nil {
				checkOneAnswer(t, left.sessions, left.in, left.history, session.Failed)
				return
			}
			checkOneAnswer(t, left.sessions, left.in, left.history, session.Finished)
		})
	}
}

func TestAnApprovedCallRunsWithItsStoredArguments(t *testing.T) {
	waits := protocol.FunctionCall{CallID: "c1", Name: "look", Arguments: `{"q":"made"}`}
	pending := session.Stop{Pending: []session.Pending{{Call: waits, Arguments: jsontext.Value(`{"q":"asked"}`)}}}
	cases := map[string]struct {
		started string
		stop    session.Stop
		effect  policy.Effect
		want    string
		ran     bool
	}{
		"asked":                         {stop: pending, effect: policy.Allow, want: `{"q":"asked"}`, ran: true},
		"asked, and asked again":        {stop: pending, effect: policy.Ask, want: `{"q":"asked"}`, ran: true},
		"asked, and now denied":         {stop: pending, effect: policy.Deny, want: `{"q":"asked"}`},
		"suspended":                     {started: `{"q":"started"}`, stop: suspending(waits), effect: policy.Ask, want: `{"q":"started"}`, ran: true},
		"suspended, with none stored":   {stop: suspending(waits), effect: policy.Allow, want: `{"q":"normalized"}`, ran: true},
		"asked, with none stored":       {stop: session.Stop{Pending: []session.Pending{{Call: waits}}}, effect: policy.Allow, want: `{"q":"normalized"}`, ran: true},
		"asked, with no object to pass": {stop: session.Stop{Pending: []session.Pending{{Call: waits, Arguments: jsontext.Value(`[]`)}}}, effect: policy.Allow},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			left := cutShort(t, waits)
			if c.started != "" {
				left.then(t, left.started("c1", c.started))
			}
			left.then(t, c.stop, session.End{Outcome: session.Stopped})
			normalized := 0
			var ran []string
			var decided string
			look := tool.Tool{Name: "look", Run: returning("looked", &ran), Normalize: func(context.Context, jsontext.Value) (jsontext.Value, error) {
				normalized++
				return jsontext.Value(`{"q":"normalized"}`), nil
			}}
			r := answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(look),
				Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
					decided = string(pc.Arguments)
					return c.effect, nil
				}),
			}.Resume(t.Context(), left.in, approving(t, left.in.Session, "c1")))
			if decided != c.want || (normalized > 0) != strings.Contains(c.want, "normalized") {
				t.Errorf("policy saw %s after %d normalizations, want %s", decided, normalized, c.want)
			}
			if !c.ran {
				if len(ran) != 0 || errorText(t, r.results[0].Output) == "" || !slices.Equal(left.store.batches[0], []string{"begin", "item"}) {
					t.Errorf("ran %q with the appends %q, want the call refused with no start", ran, left.store.batches)
				}
				return
			}
			if !slices.Equal(ran, []string{c.want}) {
				t.Errorf("ran with %q, want %s", ran, c.want)
			}
		})
	}
}

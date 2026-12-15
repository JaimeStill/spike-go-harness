package agent_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type events = iter.Seq2[agent.Event, error]

var errFull = errors.New("the disk is full")

func isEnd(batch []string) bool { return slices.Equal(batch, []string{"end"}) }

func endsIn(batch []string) bool { return batch[len(batch)-1] == "end" }

func raising(t *testing.T, seq events) (r record, raised any) {
	t.Helper()
	defer func() { raised = recover() }()
	for e, err := range seq {
		r.add(t, e, err)
	}
	return r, nil
}

func leavingAt(at string, seq events) events {
	return func(yield func(agent.Event, error) bool) {
		for e, err := range seq {
			if !yield(e, err) || err == nil && kind(e) == at {
				return
			}
		}
	}
}

func added(t *testing.T, s session.Sessions, in agent.Answer, history int) []session.Data {
	t.Helper()
	var all []session.Data
	for _, e := range open(t, s, in.Session.ID()).Branch()[history:] {
		all = append(all, e.Data)
	}
	return all
}

func checkOneAnswer(t *testing.T, s session.Sessions, in agent.Answer, history int, want session.Outcome) {
	t.Helper()
	stored := added(t, s, in, history)
	if len(stored) < 2 || stored[0] != session.Data(session.Begin{}) || stored[len(stored)-1] != session.Data(session.End{Outcome: want}) {
		t.Fatalf("the answer stored %+v, want a Begin first and a %s End last", stored, want)
	}
	for _, d := range stored[1 : len(stored)-1] {
		switch d.(type) {
		case session.Begin, session.End:
			t.Errorf("the answer stored %+v, want one Begin and one End", stored)
		}
	}
	if in.Session.Unfinished() || open(t, s, in.Session.ID()).Unfinished() {
		t.Error("the session is unfinished, want its End to have ended it")
	}
}

func endsStored(r record) int {
	ends := 0
	for _, e := range r.stored {
		if _, ok := e.Data.(session.End); ok {
			ends++
		}
	}
	return ends
}

func TestEveryWayOutOfAnAnswerStoresItsEnd(t *testing.T) {
	boom := errors.New("boom")
	calls := func(name string) func(*testing.T) []aitest.Reply {
		return func(t *testing.T) []aitest.Reply {
			return []aitest.Reply{toolReply(t, call{"c1", name, `{}`}), textReply(t, "Done.")}
		}
	}
	asRun := func(f func(cancel func())) func(*agent.Agent, *agent.Answer, func()) {
		return func(a *agent.Agent, _ *agent.Answer, cancel func()) {
			a.Trusted = sources(tool.Tool{Name: "lookup", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
				f(cancel)
				return tool.Text("found"), nil
			}})
		}
	}
	suspend := true
	cases := map[string]struct {
		replies func(*testing.T) []aitest.Reply
		adjust  func(*agent.Agent, *agent.Answer, func())
		leave   string
		want    session.Outcome
		raises  any
		fails   bool
		last    string
	}{
		"an answer":        {want: session.Finished},
		"an asked call":    {replies: calls("fetch"), want: session.Stopped},
		"a suspended call": {replies: calls("wait"), want: session.Stopped},
		"its final tool": {
			replies: calls("submit"), want: session.Finished,
			adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) { a.FinalTool = "submit" },
		},
		"a forced reply with no call": {
			replies: func(t *testing.T) []aitest.Reply { return []aitest.Reply{textReply(t, "No.")} }, want: session.Failed, fails: true, last: "turn 1",
			adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) { a.FinalTool = "submit" },
		},
		"MaxCalls": {want: session.Failed, fails: true, last: "turn 1", adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) { a.MaxCalls = 1 }},
		"a model error": {
			replies: func(*testing.T) []aitest.Reply { return []aitest.Reply{failedCall()} }, want: session.Failed, fails: true, last: "appended 1",
		},
		"a policy error": {want: session.Failed, fails: true, last: "appended 2", adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) {
			a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return "", boom })
		}},
		"a hook error": {want: session.Failed, fails: true, last: "appended 1", adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) {
			a.Hooks = beforeModel(func(_ context.Context, call int) ([]protocol.Item, error) {
				if call == 2 {
					return nil, context.Canceled
				}
				return nil, nil
			})
		}},
		"a cancel": {want: session.Cancelled, fails: true, adjust: asRun(func(cancel func()) { cancel() })},
		"an error as it is cancelled": {want: session.Cancelled, fails: true, adjust: func(a *agent.Agent, _ *agent.Answer, cancel func()) {
			a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
				cancel()
				return "", boom
			})
		}},
		"a break":           {leave: "call c1", want: session.Cancelled},
		"a break at a turn": {leave: "turn 1", want: session.Cancelled},
		"a panic":           {want: session.Failed, raises: boom, last: "appended 2", adjust: asRun(func(func()) { panic(boom) })},
		"Goexit":            {want: session.Failed, fails: true, last: "appended 2", adjust: asRun(func(func()) { runtime.Goexit() })},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			replies := calls("lookup")
			if c.replies != nil {
				replies = c.replies
			}
			client, _ := serve(t, replies(t)...)
			s, _, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Trusted: sources(
				lookup(new([]string)), fetch(new([]string), tool.Facts{}), waiting(new([]string), &suspend), submit(new([]string)),
			)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if c.adjust != nil {
				c.adjust(&a, &in, cancel)
			}
			r, raised := raising(t, leavingAt(c.leave, a.Run(ctx, in)))
			if raised != c.raises || (r.err != nil) != c.fails {
				t.Errorf("raised %v, error %v, want %v and an error %v", raised, r.err, c.raises, c.fails)
			}
			checkOneAnswer(t, s, in, 1, c.want)
			yielded := 1
			if c.want == session.Cancelled {
				yielded = 0
			}
			if got := endsStored(r); got != yielded {
				t.Errorf("%d Ends yielded in %q, want %d", got, kinds(r), yielded)
			}
			if c.want != session.Failed {
				return
			}
			last := []string{c.last}
			if c.fails {
				last = append(last, "answer failed")
			}
			if got := kinds(r); !slices.Equal(got[len(got)-len(last):], last) {
				t.Errorf("events = %q, want %q last, ahead of the failure", got, last)
			}
		})
	}
}

func TestResumeAndAwaitStoreTheirBeginAndEnd(t *testing.T) {
	boom := errors.New("boom")
	failing := func(context.Context, int) ([]protocol.Item, error) { return nil, boom }
	waits := protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`}
	resume := func(a agent.Agent, in agent.Answer) events {
		return a.Resume(t.Context(), in, approving(t, in.Session, "c1"))
	}
	await := func(a agent.Agent, in agent.Answer) events {
		return a.Await(t.Context(), in, starting("child", func(context.Context) []protocol.Item { return []protocol.Item{user("result")} }))
	}
	cases := map[string]struct {
		start   func(agent.Agent, agent.Answer) events
		waiting bool
		before  func(context.Context, int) ([]protocol.Item, error)
		policy  policy.Policy
		batches [][]string
	}{
		"a resume":            {start: resume, waiting: true, batches: [][]string{{"begin", "tool_start"}, {"item"}, {"item", "response", "end"}}},
		"a resume that fails": {start: resume, waiting: true, before: failing, batches: [][]string{{"begin", "tool_start"}, {"item"}, {"end"}}},
		"a resume that stores nothing": {
			start: resume, waiting: true,
			policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return "", boom }),
		},
		"an await":                  {start: await, batches: [][]string{{"begin", "item"}, {"item", "response", "end"}}},
		"an await whose hook fails": {start: await, before: failing, batches: [][]string{{"begin", "item"}, {"end"}}},
		"an await that stores nothing": {start: func(a agent.Agent, in agent.Answer) events {
			return a.Await(t.Context(), in, func(context.Context) error { return nil })
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			_, w, in := watching(t, user("hi"))
			if c.waiting {
				add(t, in.Session, session.Item{Item: waits}, suspending(waits))
				w.batches = nil
			}
			before := c.before
			r := collect(t, c.start(agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1, Policy: c.policy, Trusted: sources(lookup(new([]string)))}, in))
			if fails := c.before != nil || c.policy != nil; errors.Is(r.err, boom) != fails || !fails && r.err != nil {
				t.Errorf("error = %v, want %v %v", r.err, boom, fails)
			}
			checkBatches(t, w, c.batches...)
			if in.Session.Unfinished() {
				t.Error("the session is unfinished")
			}
		})
	}
}

func checkBegunAlone(t *testing.T, s session.Sessions, w *watched, in agent.Answer) {
	t.Helper()
	checkBatches(t, w, []string{"begin"})
	if !open(t, s, in.Session.ID()).Unfinished() {
		t.Error("the session isn't unfinished in the model call")
	}
}

func TestAnAnswerWithNoInputBeginsBeforeItsModelCall(t *testing.T) {
	begun := []session.Data{session.Begin{}, session.Item{Item: user("input")}}
	lefts := map[string][]session.Data{
		"a failed answer":    append(slices.Clip(begun), session.End{Outcome: session.Failed}),
		"a cancelled answer": append(slices.Clip(begun), session.End{Outcome: session.Cancelled}),
		"one cut off":        begun,
	}
	broken := textReply(t, "Par")
	broken.Frames = broken.Frames[:2]
	ways := map[string]struct {
		replies []aitest.Reply
		want    session.Outcome
		batches [][]string
	}{
		"finishing after two model calls": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done.")}, want: session.Finished,
			batches: [][]string{{"begin"}, {"item", "response"}, {"tool_start"}, {"item"}, {"item", "response", "end"}},
		},
		"failing in the first": {replies: []aitest.Reply{broken}, want: session.Failed, batches: [][]string{{"begin"}, {"end"}}},
	}
	for after, left := range lefts {
		for way, c := range ways {
			t.Run("after "+after+", "+way, func(t *testing.T) {
				client, _ := serve(t, c.replies...)
				s, w, in := watching(t)
				add(t, in.Session, left...)
				w.batches = nil
				in = openAnswer(t, s, in)
				seen := false
				r := collect(t, handling(agent.Agent{
					Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
				}.Run(t.Context(), in), func(e agent.Event) {
					if _, ok := e.(agent.ModelEvent); ok && !seen {
						seen = true
						checkBegunAlone(t, s, w, in)
					}
				}))
				if !seen || (r.err != nil) != (c.want == session.Failed) {
					t.Errorf("error %v, a model event seen %v, want one seen and the answer %s", r.err, seen, c.want)
				}
				checkBatches(t, w, c.batches...)
				checkAppended(t, s, in, r, len(left))
				checkOneAnswer(t, s, in, len(left), c.want)
			})
		}
	}
}

func TestAnAnswerCancelledAheadOfItsModelCallStoresNoBegin(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	_, w, in := watching(t, user("hi"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	before := func(context.Context, int) ([]protocol.Item, error) {
		cancel()
		return nil, nil
	}
	r := collect(t, agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1}.Run(ctx, in))
	if !errors.Is(r.err, context.Canceled) || len(reqs()) != 0 {
		t.Errorf("error %v after %d model calls, want context.Canceled after none", r.err, len(reqs()))
	}
	checkBatches(t, w)
}

func TestEveryRestartWithNoInputLeavesItsBegin(t *testing.T) {
	const restarts = 3
	client, reqs := serve(t, failedCall(), failedCall(), failedCall(), textReply(t, "Done."))
	s, w, in := watching(t)
	add(t, in.Session, session.Begin{}, session.Item{Item: user("input")})
	w.batches = nil
	w.during = func(batch []string) error {
		if isEnd(batch) {
			return errFull
		}
		return nil
	}
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1}
	for n := range restarts {
		in = openAnswer(t, s, in)
		if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, errFull) {
			t.Fatalf("error = %v, want the End's", r.err)
		}
		checkBatches(t, w, slices.Repeat([][]string{{"begin"}}, n+1)...)
		if !open(t, s, in.Session.ID()).Unfinished() {
			t.Errorf("restart %d left the session finished", n+1)
		}
	}
	in = openAnswer(t, s, in)
	if r := answered(t, a.Run(t.Context(), in)); r.result.Response == nil || len(reqs()) != restarts+1 {
		t.Errorf("result %+v after %d model calls, want the last one's response after %d", r.result, len(reqs()), restarts+1)
	}
}

func TestAnAwaitWokenWithNoInputBeginsAtItsModelCall(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	s, w, in := watching(t, user("hi"))
	wake, release := make(chan struct{}, 1), make(chan struct{})
	in.Wake = wake
	waited, called := false, false
	answered(t, handling(agent.Agent{Client: client, Model: "agent", MaxCalls: 2}.Await(t.Context(), in, func(ctx context.Context) error {
		return task.Start(ctx, "child", until(release))
	}), func(e agent.Event) {
		switch e.(type) {
		case agent.Waiting:
			if !waited {
				waited = true
				checkBatches(t, w)
				wake <- struct{}{}
			}
		case agent.ModelEvent:
			if !called {
				called = true
				checkBegunAlone(t, s, w, in)
				close(release)
			}
		}
	}))
	if !waited || !called {
		t.Errorf("waited %v, called the model %v, want both", waited, called)
	}
	checkOneAnswer(t, s, in, 1, session.Finished)
}

func TestAnAnswerCutOffAfterItsEndKeepsItsOutcome(t *testing.T) {
	first, replied := []string{"begin", "item"}, []string{"item", "response", "end"}
	answers := map[string]struct {
		reply   aitest.Reply
		final   string
		want    session.Outcome
		batches [][]string
	}{
		"finished":                       {reply: textReply(t, "Done."), want: session.Finished, batches: [][]string{first, replied}},
		"failed at a reply with no call": {reply: textReply(t, "No."), final: "lookup", want: session.Failed, batches: [][]string{first, replied}},
		"failed at its most model calls": {
			reply: toolReply(t, call{"c1", "lookup", `{}`}), want: session.Failed,
			batches: [][]string{first, {"item", "response"}, {"tool_start"}, {"item", "end"}},
		},
	}
	cuts := map[string]func(agent.Event) bool{
		"its Appended": func(e agent.Event) bool {
			appended, _ := e.(agent.Appended)
			return slices.ContainsFunc(appended.Entries, func(e session.Entry) bool {
				_, ends := e.Data.(session.End)
				return ends
			})
		},
		"its TurnEnd": func(e agent.Event) bool { return kind(e) == "turn 1" },
	}
	for name, c := range answers {
		for at, reached := range cuts {
			for _, leave := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, cut off at %s, the loop left %v", name, at, leave), func(t *testing.T) {
					client, _ := serve(t, c.reply)
					s, w, in := watching(t, user("hi"))
					in.Input = []protocol.Item{user("input")}
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					var r record
					cut := false
					for e, err := range (agent.Agent{
						Client: client, Model: "agent", MaxCalls: 1, FinalTool: c.final, Trusted: sources(lookup(new([]string))),
					}).Run(ctx, in) {
						r.add(t, e, err)
						if err != nil || !reached(e) {
							continue
						}
						cut = true
						if leave {
							break
						}
						cancel()
					}
					if !cut || leave != (r.err == nil) || !leave && !errors.Is(r.err, context.Canceled) {
						t.Errorf("cut off %v, error %v, want context.Canceled unless the loop was left", cut, r.err)
					}
					checkBatches(t, w, c.batches...)
					checkOneAnswer(t, s, in, 1, c.want)
				})
			}
		}
	}
}

func TestAFailedEndSharesTheTurnsAppendOnlyWhenNoTaskIsLeft(t *testing.T) {
	first, start := []string{"begin", "item"}, []string{"tool_start"}
	failures := map[string]struct {
		reply         aitest.Reply
		most          int
		final         string
		want          string
		shared, apart [][]string
	}{
		"a reply with no call": {
			reply: textReply(t, "No."), most: 2, final: "lookup", want: "the response calls no tool",
			shared: [][]string{first, {"item", "response", "end"}},
			apart:  [][]string{first, {"item", "response"}, {"end"}},
		},
		"its most model calls": {
			reply: toolReply(t, call{"c1", "lookup", `{}`}, call{"c2", "missing", `{}`}), most: 1, want: agent.ErrMaxCalls.Error(),
			shared: [][]string{first, {"item", "item", "response"}, start, {"item"}, {"item", "end"}},
			apart:  [][]string{first, {"item", "item", "response"}, start, {"item"}, {"item"}, {"end"}},
		},
	}
	for name, c := range failures {
		for _, tasks := range []string{"no task", "a task running", "a task's items to deliver"} {
			t.Run(name+", with "+tasks, func(t *testing.T) {
				client, reqs := serve(t, c.reply)
				s, w, in := watching(t, user("hi"))
				in.Input = []protocol.Item{user("input")}
				release, ended := make(chan struct{}), make(chan struct{})
				before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
					if tasks == "no task" {
						return nil, nil
					}
					if err := task.Start(ctx, "child", until(release, user("result"))); err != nil || tasks == "a task running" {
						return nil, err
					}
					close(release)
					<-ended
					return nil, nil
				}
				r := collect(t, handling(agent.Agent{
					Hooks:  beforeModel(before),
					Client: client, Model: "agent", MaxCalls: c.most, FinalTool: c.final, Trusted: sources(lookup(new([]string))),
				}.Run(t.Context(), in), func(e agent.Event) {
					if _, ok := e.(agent.TaskEnd); ok {
						close(ended)
					}
				}))
				if r.err == nil || !strings.Contains(r.err.Error(), c.want) || len(r.turns) != 1 || len(reqs()) != 1 {
					t.Errorf("error %v after %d turns and %d model calls, want %q after one", r.err, len(r.turns), len(reqs()), c.want)
				}
				want := c.apart
				if tasks == "no task" {
					want = c.shared
				}
				checkBatches(t, w, want...)
				checkAppended(t, s, in, r, 1)
				checkOneAnswer(t, s, in, 1, session.Failed)
			})
		}
	}
}

func TestAReplyWithNoCallFailsTheNextAnswerWhenATaskRanAtTheCrash(t *testing.T) {
	client, reqs := serve(t, textReply(t, "No."))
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
	a := agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 2, FinalTool: "submit", Trusted: sources(submit(new([]string)))}
	collect(t, a.Run(t.Context(), in))
	checkBatches(t, w, []string{"begin"}, []string{"item", "response"})
	w.during, w.batches = nil, nil
	in = openAnswer(t, s, agent.Answer{Session: in.Session})
	a.Hooks = nil
	history := len(in.Session.Branch())
	r := collect(t, a.Run(t.Context(), in))
	if r.err == nil || !strings.Contains(r.err.Error(), "model call 1: the response calls no tool") || len(reqs()) != 1 {
		t.Errorf("error %v after %d model calls, want the first answer's failure and no second call", r.err, len(reqs()))
	}
	checkBatches(t, w, []string{"begin", "end"})
	checkOneAnswer(t, s, in, history, session.Failed)
}

func TestAnEndSharesTheLastAppendOnlyWhenNoTaskIsLeft(t *testing.T) {
	turn, shared, end := []string{"item", "response"}, []string{"item", "response", "end"}, []string{"end"}
	first := []string{"begin", "item"}
	cases := map[string]struct {
		wake    bool
		started bool
		late    bool
		items   []protocol.Item
		batches [][]string
	}{
		"a wake and no task":                      {wake: true, batches: [][]string{first, shared}},
		"a task that ends in the append, quietly": {started: true, batches: [][]string{first, turn, end}},
		"a task that ends in the append, with items": {
			started: true, items: []protocol.Item{user("result")}, batches: [][]string{first, turn, {"item"}, shared},
		},
		"a task started in the append": {
			late: true, items: []protocol.Item{user("result")}, batches: [][]string{first, shared, first, shared},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			url, reqs := endpoint(t, textReply(t, "First."), textReply(t, "Second."))
			synctest.Test(t, func(t *testing.T) {
				_, w, in := watching(t, user("hi"))
				in.Input = []protocol.Item{user("input")}
				wake, release := make(chan struct{}, 1), make(chan struct{})
				in.Wake = wake
				var answer context.Context
				before := func(ctx context.Context, call int) ([]protocol.Item, error) {
					answer = ctx
					if c.started && call == 1 {
						return nil, task.Start(ctx, "child", until(release, c.items...))
					}
					return nil, nil
				}
				turns := 0
				w.during = func(batch []string) error {
					if !isTurn(batch) {
						return nil
					}
					if turns++; turns > 1 {
						return nil
					}
					if c.wake {
						wake <- struct{}{}
					}
					if c.late {
						if err := task.Start(answer, "child", until(release, c.items...)); err != nil {
							return err
						}
					}
					close(release)
					synctest.Wait()
					return nil
				}
				r := answered(t, agent.Agent{Hooks: beforeModel(before), Client: dial(t, url, nil), Model: "agent", MaxCalls: 3}.Run(t.Context(), in))
				checkBatches(t, w, c.batches...)
				if want := 1 + len(c.items); len(reqs()) != want || len(r.turns) != want {
					t.Errorf("model calls %d, turns %d, want %d", len(reqs()), len(r.turns), want)
				}
				if in.Session.Unfinished() {
					t.Error("the session is unfinished")
				}
			})
		})
	}
}

func TestAnEndThatCannotBeStoredJoinsTheAnswersError(t *testing.T) {
	boom := errors.New("boom")
	ends := func(batch []string) error {
		if slices.Contains(batch, "end") {
			return errFull
		}
		return nil
	}
	cases := map[string]struct {
		run    func(cancel func())
		decide error
		during func(batch []string) error
		want   []error
		raises any
	}{
		"of a successful answer": {during: ends, want: []error{errFull}},
		"of a failed one":        {decide: boom, during: ends, want: []error{boom, errFull}},
		"of a cancelled one":     {run: func(cancel func()) { cancel() }, during: ends, want: []error{errFull, context.Canceled}},
		"of one that panicked":   {run: func(func()) { panic(boom) }, during: ends, raises: boom},
		"as the store panics too": {run: func(func()) { panic(boom) }, raises: boom, during: func(batch []string) error {
			if endsIn(batch) {
				panic("the store's")
			}
			return nil
		}},
		"as the store calls Goexit too": {run: func(func()) { panic(boom) }, raises: boom, during: func(batch []string) error {
			if endsIn(batch) {
				runtime.Goexit()
			}
			return nil
		}},
		"as both call Goexit": {run: func(func()) { runtime.Goexit() }, during: func(batch []string) error {
			if endsIn(batch) {
				runtime.Goexit()
			}
			return nil
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done."))
			s, w, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			w.during = c.during
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			look := lookup(new([]string))
			look.Run = func(context.Context, tool.Call) (tool.Result, error) {
				if c.run != nil {
					c.run(cancel)
				}
				return tool.Text("found"), nil
			}
			r, raised := raising(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look),
				Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return policy.Allow, c.decide }),
			}.Run(ctx, in))
			if raised != c.raises || (r.err != nil) != (c.raises == nil) {
				t.Errorf("raised %v, error %v, want %v or an error", raised, r.err, c.raises)
			}
			for _, want := range c.want {
				if !errors.Is(r.err, want) {
					t.Errorf("error = %v, want it to match %v", r.err, want)
				}
			}
			if endsStored(r) != 0 || !in.Session.Unfinished() || !open(t, s, in.Session.ID()).Unfinished() {
				t.Errorf("%d Ends yielded, unfinished %v, want none and the session unfinished", endsStored(r), in.Session.Unfinished())
			}
		})
	}
}

func TestAnAnswerWhoseFinishingAppendFailsEndsFailed(t *testing.T) {
	for name, tasks := range map[string]bool{"sharing the turn's": false, "an append of its own": true} {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			s, w, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			release := make(chan struct{})
			var hooks []hook.Hooks
			if tasks {
				hooks = beforeModel(func(ctx context.Context, _ int) ([]protocol.Item, error) {
					return nil, task.Start(ctx, "child", until(release))
				})
			}
			failures := 0
			w.during = func(batch []string) error {
				if slices.Contains(batch, "end") && failures == 0 {
					failures++
					return errFull
				}
				return nil
			}
			r := collect(t, handling(agent.Agent{Hooks: hooks, Client: client, Model: "agent", MaxCalls: 2}.Run(t.Context(), in), func(e agent.Event) {
				if _, ok := e.(agent.Waiting); ok {
					close(release)
				}
			}))
			if !errors.Is(r.err, errFull) || errors.Is(r.err, store.ErrConflict) || failures != 1 {
				t.Errorf("error %v after %d failures, want the store's after one", r.err, failures)
			}
			checkOneAnswer(t, s, in, 1, session.Failed)
		})
	}
}

func TestAnAppendThatFailedButLandedIsNotFollowed(t *testing.T) {
	cases := map[string]struct {
		lands      []string
		replies    []aitest.Reply
		conflicts  bool
		unfinished bool
		batches    [][]string
	}{
		"the first": {
			lands: []string{"begin", "item"}, replies: []aitest.Reply{textReply(t, "never")}, unfinished: true,
			batches: [][]string{{"begin", "item"}},
		},
		"a reply's": {
			lands: []string{"item", "response"}, replies: []aitest.Reply{toolReply(t, call{"c1", "lookup", `{}`})}, conflicts: true, unfinished: true,
			batches: [][]string{{"begin", "item"}, {"item", "response"}},
		},
		"a start's": {
			lands: []string{"tool_start"}, replies: []aitest.Reply{toolReply(t, call{"c1", "lookup", `{}`})}, conflicts: true, unfinished: true,
			batches: [][]string{{"begin", "item"}, {"item", "response"}, {"tool_start"}},
		},
		"an output's": {
			lands: []string{"item"}, replies: []aitest.Reply{toolReply(t, call{"c1", "lookup", `{}`})}, conflicts: true, unfinished: true,
			batches: [][]string{{"begin", "item"}, {"item", "response"}, {"tool_start"}, {"item"}},
		},
		"the finishing one": {
			lands: []string{"item", "response", "end"}, replies: []aitest.Reply{textReply(t, "Done.")}, conflicts: true,
			batches: [][]string{{"begin", "item"}, {"item", "response", "end"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, c.replies...)
			s, w, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			w.after = func(batch []string) error {
				if slices.Equal(batch, c.lands) {
					return errFull
				}
				return nil
			}
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)))}.Run(t.Context(), in))
			if !errors.Is(r.err, errFull) || errors.Is(r.err, store.ErrConflict) != c.conflicts {
				t.Errorf("error = %v, want the store's, beside a conflict %v", r.err, c.conflicts)
			}
			checkBatches(t, w, c.batches...)
			if got := open(t, s, in.Session.ID()).Unfinished(); got != c.unfinished {
				t.Errorf("reopened, unfinished = %v, want %v", got, c.unfinished)
			}
		})
	}
}

func TestAConflictAtTheEndJoinsTheAnswersErrorAndStoresNothing(t *testing.T) {
	boom := errors.New("boom")
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}))
	s, w, in := watching(t, user("hi"))
	in.Input = []protocol.Item{user("input")}
	r := collect(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
		Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
			add(t, open(t, s, in.Session.ID()), data(user("theirs"))...)
			return "", boom
		}),
	}.Run(t.Context(), in))
	if !errors.Is(r.err, boom) || !errors.Is(r.err, store.ErrConflict) {
		t.Errorf("error = %v, want both %v and ErrConflict", r.err, boom)
	}
	checkBatches(t, w, []string{"begin", "item"}, []string{"item", "response"}, []string{"item"})
}

func TestAHostsConflictDoesNotKeepTheEndFromBeingStored(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}))
	s, _, in := watching(t, user("hi"))
	in.Input = []protocol.Item{user("input")}
	collect(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
		Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return "", store.ErrConflict }),
	}.Run(t.Context(), in))
	checkOneAnswer(t, s, in, 1, session.Failed)
}

func TestAnEndIsStoredOnceTheTasksHaveEnded(t *testing.T) {
	for _, leave := range []string{"", "call c1"} {
		t.Run("left at "+leave, func(t *testing.T) {
			url, _ := endpoint(t, toolReply(t, call{"c1", "lookup", `{}`}))
			synctest.Test(t, func(t *testing.T) {
				_, w, in := watching(t, user("hi"))
				in.Input = []protocol.Item{user("input")}
				ended, first := false, false
				before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
					return nil, task.Start(ctx, "child", lingering(&ended))
				}
				w.during = func(batch []string) error {
					if endsIn(batch) {
						first = ended
					}
					return nil
				}
				raising(t, leavingAt(leave, agent.Agent{Hooks: beforeModel(before), Client: dial(t, url, nil), Model: "agent", MaxCalls: 1, Trusted: sources(lookup(new([]string)))}.Run(t.Context(), in)))
				if !first {
					t.Error("the End was stored before the task had ended, or not at all")
				}
			})
		})
	}
}

func replied(text string) []session.Data {
	return []session.Data{
		session.Item{Item: protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: text}}}},
		session.Response{Call: 1, Model: served},
	}
}

func TestAnUnfinishedSessionWhoseReplyWasCompleteOnlyEnds(t *testing.T) {
	fc := protocol.FunctionCall{CallID: "c0", Name: "lookup", Arguments: `{}`}
	begun := []session.Data{session.Begin{}, session.Item{Item: user("input")}}
	complete := slices.Concat(begun, replied("Done."))
	again := []protocol.Item{user("again")}
	run := func(a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) }
	await := func(a agent.Agent, in agent.Answer) events {
		return a.Await(t.Context(), in, func(context.Context) error { return nil })
	}
	ends, answers := [][]string{{"begin", "end"}}, [][]string{{"begin"}, {"item", "response", "end"}}
	answersInput := [][]string{{"begin", "item"}, {"item", "response", "end"}}
	cases := map[string]struct {
		left       []session.Data
		start      func(agent.Agent, agent.Answer) events
		input      []protocol.Item
		before     []protocol.Item
		final      string
		batches    [][]string
		fails      bool
		unfinished bool
	}{
		"a run":                             {left: complete, start: run, batches: ends},
		"a run with a final tool":           {left: complete, start: run, final: "lookup", batches: ends, fails: true},
		"a run with a final tool and input": {left: complete, start: run, final: "lookup", input: again, batches: [][]string{{"begin", "item"}, {"item", "response"}, {"tool_start"}, {"item", "end"}}},
		"a run after an empty reply":        {left: slices.Concat(begun, replied("")[1:]), start: run, batches: ends},
		"a run with input":                  {left: complete, start: run, input: again, batches: answersInput},
		"a run with a hook's items":         {left: complete, start: run, before: again, batches: answersInput},
		"a run after a finished answer":     {left: slices.Concat(complete, []session.Data{session.End{Outcome: session.Finished}}), start: run, batches: answers},
		"a run cut off in a call after a finished answer": {
			left: slices.Concat(complete, []session.Data{session.End{Outcome: session.Finished}, session.Begin{}}), start: run, batches: answers,
		},
		"a run cut off in a call after a move back to a reply": {left: slices.Concat(complete, []session.Data{session.Begin{}}), start: run, batches: answers},
		"a run in a session with no Begin":                     {left: complete[1:], start: run, batches: answers},
		"a run after a host's own item":                        {left: slices.Concat(complete, data(user("and?"))), start: run, batches: answers},
		"a run after another's input":                          {left: slices.Concat(complete, begun), start: run, batches: answers},
		"a run cut off in a model call":                        {left: begun, start: run, batches: answers},
		"a run cut off between two turns": {
			left:  slices.Concat(begun, data(fc), replied("")[1:], data(protocol.FunctionCallOutput{CallID: "c0", Output: "found"})),
			start: run, batches: answers,
		},
		"an await":                         {left: complete, start: await, batches: ends},
		"an await with input":              {left: complete, start: await, input: again, batches: ends},
		"an await with a final tool":       {left: complete, start: await, final: "lookup", batches: ends, fails: true},
		"an await after a finished answer": {left: slices.Concat(complete, []session.Data{session.End{Outcome: session.Finished}}), start: await},
		"an await cut off in a model call": {left: begun, start: await, unfinished: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Answered."))
			if c.final != "" {
				client, reqs = serve(t, toolReply(t, call{"c1", c.final, `{}`}))
			}
			s, w, in := watching(t, user("hi"))
			add(t, in.Session, c.left...)
			w.batches = nil
			in = openAnswer(t, s, in)
			in.Input = c.input
			before := func(context.Context, int) ([]protocol.Item, error) { return c.before, nil }
			r := collect(t, c.start(agent.Agent{
				Hooks:  beforeModel(before),
				Client: client, Model: "agent", MaxCalls: 1, FinalTool: c.final, Trusted: sources(lookup(new([]string))),
			}, in))
			checkBatches(t, w, c.batches...)
			if (r.err != nil) != c.fails || c.fails && !strings.Contains(r.err.Error(), "model call 1: the response calls no tool") {
				t.Errorf("error = %v, want the live answer's failure %v", r.err, c.fails)
			}
			if c.fails {
				checkOneAnswer(t, s, in, 1+len(c.left), session.Failed)
			}
			models := 0
			if slices.ContainsFunc(c.batches, isTurn) {
				models = 1
			}
			if len(reqs()) != models || (r.result.Response != nil) != (models == 1) {
				t.Errorf("model calls %d, result %+v, want %d and a Response only with one", len(reqs()), r.result, models)
			}
			if models == 0 && !reflect.DeepEqual(r.result, agent.Result{}) {
				t.Errorf("result = %+v, want an empty one", r.result)
			}
			if got := in.Session.Unfinished(); got != c.unfinished {
				t.Errorf("unfinished = %v, want %v", got, c.unfinished)
			}
		})
	}
}

func TestAnUnfinishedSessionWithNothingToAddWaitsOnItsTasks(t *testing.T) {
	cases := map[string]struct {
		items   []protocol.Item
		wake    bool
		befores int
		models  int
		batches [][]string
	}{
		"that end with items": {
			items: []protocol.Item{user("result")}, befores: 2, models: 1, batches: [][]string{{"begin", "item"}, {"item", "response", "end"}},
		},
		"that end with none": {befores: 1, batches: [][]string{{"begin", "end"}}},
		"through a wake":     {wake: true, befores: 2, batches: [][]string{{"begin", "end"}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Answered."))
			_, w, in := watching(t, user("hi"))
			add(t, in.Session, slices.Concat([]session.Data{session.Begin{}}, replied("Done."))...)
			w.batches = nil
			wake, release := make(chan struct{}, 1), make(chan struct{})
			in.Wake = wake
			var places []int
			before := func(ctx context.Context, call int) ([]protocol.Item, error) {
				if places = append(places, call); len(places) == 1 {
					return nil, task.Start(ctx, "child", until(release, c.items...))
				}
				return nil, nil
			}
			answered(t, handling(agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in), func(e agent.Event) {
				if _, ok := e.(agent.Waiting); !ok {
					return
				}
				if c.wake && len(wake) == 0 && len(places) == 1 {
					wake <- struct{}{}
					return
				}
				close(release)
			}))
			checkBatches(t, w, c.batches...)
			if want := slices.Repeat([]int{1}, c.befores); !slices.Equal(places, want) || len(reqs()) != c.models {
				t.Errorf("the hook was called for %v, model calls %d, want %v and %d", places, len(reqs()), want, c.models)
			}
		})
	}
}

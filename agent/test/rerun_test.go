package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	madeArgs   = `{"q":"made"}`
	normalArgs = `{"q":"normal"}`
)

func interruptedTimes(n int) string {
	return fmt.Sprintf(`{"error":"the call was interrupted %d times and may have run"}`, n)
}

type crashing struct {
	sessions   session.Sessions
	store      *watched
	in         agent.Answer
	agent      agent.Agent
	crash      bool
	suspend    bool
	runs       []tool.Call
	normalized int
}

func crashes(t *testing.T, reruns int, effect policy.Effect) *crashing {
	t.Helper()
	client, _ := serve(t, toolReply(t, call{"c1", "work", madeArgs}), textReply(t, "Done."))
	c := &crashing{}
	c.sessions, c.store, c.in = watching(t, user("hi"))
	work := tool.Tool{
		Name: "work", Facts: tool.Facts{ReplaySafe: true},
		Normalize: func(context.Context, jsontext.Value) (jsontext.Value, error) {
			c.normalized++
			return jsontext.Value(normalArgs), nil
		},
		Run: func(_ context.Context, made tool.Call) (tool.Result, error) {
			made.Arguments = slices.Clone(made.Arguments)
			c.runs = append(c.runs, made)
			if c.crash {
				c.store.during = func([]string) error { return errFull }
			}
			if c.suspend {
				return tool.Result{}, tool.ErrSuspend
			}
			return tool.Text("worked"), nil
		},
	}
	c.agent = agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2, MaxReruns: reruns, Trusted: sources(work),
		Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
			if string(pc.Arguments) != normalArgs {
				t.Errorf("the policy saw %s, want %s", pc.Arguments, normalArgs)
			}
			return effect, nil
		}),
	}
	return c
}

func (c *crashing) answer(t *testing.T, crash, suspend bool, decisions ...agent.Decision) record {
	t.Helper()
	c.in, c.store.during, c.crash, c.suspend = openAnswer(t, c.sessions, c.in), nil, crash, suspend
	seq := c.agent.Run(t.Context(), c.in)
	if len(decisions) > 0 {
		seq = c.agent.Resume(t.Context(), c.in, decisions)
	}
	r := collect(t, seq)
	if crash != errors.Is(r.err, errFull) || !crash && r.err != nil {
		t.Fatalf("error = %v, want a crash %v", r.err, crash)
	}
	return r
}

func (c *crashing) check(t *testing.T, groups ...int) {
	t.Helper()
	var keys []string
	var got []int
	for _, run := range c.runs {
		if run.RunKey == "" || run.ID != "c1" || string(run.Arguments) != normalArgs {
			t.Errorf("a run received %+v, want c1 with a key and %s", run, normalArgs)
		}
		switch n := len(keys); {
		case n > 0 && keys[n-1] == run.RunKey:
			got[n-1]++
		case slices.Contains(keys, run.RunKey):
			t.Errorf("the key %q came back after another", run.RunKey)
		default:
			keys, got = append(keys, run.RunKey), append(got, 1)
		}
	}
	if !slices.Equal(got, groups) || c.normalized != 1 {
		t.Errorf("runs by key = %v after %d normalizations, want %v after one", got, c.normalized, groups)
	}
}

func TestACutOffCallIsRunAgainOnlyWhenEveryConditionHolds(t *testing.T) {
	safe := tool.Facts{ReplaySafe: true}
	cases := map[string]struct {
		facts     tool.Facts
		untrusted bool
		gone      bool
		effect    policy.Effect
		starts    int
		reruns    int
		want      string
		decided   int
	}{
		"all hold":                      {facts: safe, effect: policy.Allow, starts: 1, reruns: 1, want: "worked", decided: 1},
		"the policy asks":               {facts: safe, effect: policy.Ask, starts: 1, reruns: 1, want: "worked", decided: 1},
		"one rerun is left":             {facts: safe, effect: policy.Allow, starts: 2, reruns: 2, want: "worked", decided: 1},
		"the policy denies":             {facts: safe, effect: policy.Deny, starts: 1, reruns: 1, want: interrupted, decided: 1},
		"the tool isn't replay-safe":    {effect: policy.Allow, starts: 1, reruns: 1, want: interrupted},
		"the tool is read-only":         {facts: tool.Facts{ReadOnly: true}, effect: policy.Allow, starts: 1, reruns: 1, want: interrupted},
		"the source isn't trusted":      {facts: safe, untrusted: true, effect: policy.Allow, starts: 1, reruns: 1, want: interrupted},
		"the tool is gone":              {gone: true, effect: policy.Allow, starts: 1, reruns: 1, want: interrupted},
		"the limit is zero":             {facts: safe, effect: policy.Allow, starts: 1, want: interrupted},
		"the limit is below zero":       {facts: safe, effect: policy.Allow, starts: 1, reruns: -1, want: interrupted},
		"no rerun is left":              {facts: safe, effect: policy.Allow, starts: 2, reruns: 1, want: interruptedTimes(2)},
		"the limit was lowered":         {facts: safe, effect: policy.Allow, starts: 4, reruns: 2, want: interruptedTimes(4)},
		"not replay-safe, at the limit": {effect: policy.Allow, starts: 2, reruns: 1, want: interrupted},
		"not trusted, at the limit":     {facts: safe, untrusted: true, effect: policy.Allow, starts: 2, reruns: 1, want: interrupted},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			left := cutShort(t, protocol.FunctionCall{CallID: "c1", Name: "work", Arguments: madeArgs})
			for range c.starts {
				left.then(t, left.started("c1", normalArgs))
			}
			var runs []tool.Call
			var seen []string
			work := tool.Tool{
				Name: "work", Facts: c.facts,
				Normalize: func(_ context.Context, args jsontext.Value) (jsontext.Value, error) {
					t.Error("Normalize ran, want the stored arguments taken as they are")
					return args, nil
				},
				Run: func(_ context.Context, made tool.Call) (tool.Result, error) {
					runs = append(runs, made)
					return tool.Text("worked"), nil
				},
			}
			a := agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, MaxReruns: c.reruns,
				Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
					seen = append(seen, string(pc.Arguments))
					return c.effect, nil
				}),
			}
			switch {
			case c.gone:
			case c.untrusted:
				a.Untrusted = sources(work)
			default:
				a.Trusted = sources(work)
			}
			r := answered(t, a.Run(t.Context(), left.in))
			if len(r.results) != 1 || text(r.results[0]) != c.want || !slices.Equal(seen, slices.Repeat([]string{normalArgs}, c.decided)) {
				t.Errorf("results %+v after the policy saw %q, want %s after %d decisions", r.results, seen, c.want, c.decided)
			}
			last := []string{"item", "response", "end"}
			if c.want != "worked" {
				if len(runs) != 0 {
					t.Errorf("the tool ran with %+v, want no run", runs)
				}
				checkBatches(t, left.store, []string{"begin", "item"}, last)
			} else {
				if len(runs) != 1 || runs[0].RunKey != "lost" || runs[0].ID != "c1" || string(runs[0].Arguments) != normalArgs {
					t.Errorf("the tool ran with %+v, want once with its start's key and arguments", runs)
				}
				checkBatches(t, left.store, []string{"begin", "tool_start"}, []string{"item"}, last)
				if got := added(t, left.sessions, left.in, left.history)[1]; !reflect.DeepEqual(got, session.Data(left.started("c1", normalArgs))) {
					t.Errorf("the rerun's start = %+v, want the first's again", got)
				}
			}
			if len(reqs()) != 1 || r.result.Response.OutputText() != "Done." || len(r.calls) != 0 {
				t.Errorf("model calls %d, ToolCalls %d, want the answer to go on with one and none", len(reqs()), len(r.calls))
			}
			checkAppended(t, left.sessions, left.in, r, left.history)
		})
	}
}

func TestACallThatCrashesEveryRunReachesTheLimit(t *testing.T) {
	for reruns := range 3 {
		for _, effect := range []policy.Effect{policy.Allow, policy.Ask} {
			t.Run(fmt.Sprintf("%d reruns, %s", reruns, effect), func(t *testing.T) {
				c := crashes(t, reruns, effect)
				if effect == policy.Ask {
					if r := c.answer(t, false, false); len(r.result.Pending) != 1 {
						t.Fatalf("result = %+v, want the call asked", r.result)
					}
					c.answer(t, true, false, agent.Decision{CallID: "c1", Approve: true})
				} else {
					c.answer(t, true, false)
				}
				for range reruns {
					c.answer(t, true, false)
				}
				r := c.answer(t, false, false)
				want := interrupted
				if reruns > 0 {
					want = interruptedTimes(reruns + 1)
				}
				if got := text(r.results[0]); got != want || r.result.Response.OutputText() != "Done." {
					t.Errorf("output %s and result %+v, want %s and the model's answer", got, r.result, want)
				}
				c.check(t, reruns+1)
			})
		}
	}
}

func TestAnApprovalAfterASuspensionStartsTheCountAgain(t *testing.T) {
	c := crashes(t, 1, policy.Allow)
	approve := agent.Decision{CallID: "c1", Approve: true}
	c.answer(t, true, false)
	if r := c.answer(t, false, true); len(r.result.Suspended) != 1 {
		t.Fatalf("result = %+v, want the rerun suspended", r.result)
	}
	c.answer(t, true, false, approve)
	if r := c.answer(t, false, true); len(r.result.Suspended) != 1 {
		t.Fatalf("result = %+v, want the second rerun suspended", r.result)
	}
	c.answer(t, true, false, approve)
	c.answer(t, true, false)
	if r := c.answer(t, false, false); text(r.results[0]) != interruptedTimes(2) {
		t.Errorf("output = %s, want %s", text(r.results[0]), interruptedTimes(2))
	}
	c.check(t, 2, 2, 2)
}

func TestARerunGoesOnAsAFirstRunDoes(t *testing.T) {
	boom := errors.New("boom")
	start, end := []string{"begin", "tool_start"}, []string{"item", "response", "end"}
	cases := map[string]struct {
		run     func(cancel func()) (tool.Result, error)
		final   string
		raises  any
		fails   error
		output  string
		waits   bool
		outcome session.Outcome
		models  int
		batches [][]string
	}{
		"it succeeds": {
			run:    func(func()) (tool.Result, error) { return tool.Text("worked"), nil },
			output: "worked", outcome: session.Finished, models: 1, batches: [][]string{start, {"item"}, end},
		},
		"it fails": {
			run:    func(func()) (tool.Result, error) { return tool.Result{}, boom },
			output: `{"error":"boom"}`, outcome: session.Finished, models: 1, batches: [][]string{start, {"item"}, end},
		},
		"it suspends": {
			run:   func(func()) (tool.Result, error) { return tool.Result{}, tool.ErrSuspend },
			waits: true, outcome: session.Stopped, batches: [][]string{start, {"stop", "end"}},
		},
		"it panics": {
			run:    func(func()) (tool.Result, error) { panic(boom) },
			raises: boom, output: failedStart, outcome: session.Failed, batches: [][]string{start, {"item", "end"}},
		},
		"it is cancelled": {
			run:   func(cancel func()) (tool.Result, error) { cancel(); return tool.Result{}, context.Canceled },
			fails: context.Canceled, output: cancelledStart, outcome: session.Cancelled, batches: [][]string{start, {"item", "end"}},
		},
		"it succeeds though cancelled": {
			run:   func(cancel func()) (tool.Result, error) { cancel(); return tool.Text("worked"), nil },
			fails: context.Canceled, output: "worked", outcome: session.Cancelled, batches: [][]string{start, {"item"}, {"end"}},
		},
		"it is the final tool's": {
			run:   func(func()) (tool.Result, error) { return tool.Text("worked"), nil },
			final: "work", output: "worked", outcome: session.Finished, batches: [][]string{start, {"item", "end"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			left := cutShort(t, made("c1", "work"))
			left.then(t, left.started("c1", `{}`))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ran := 0
			a := agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, MaxReruns: 5, FinalTool: c.final,
				Trusted: sources(tool.Tool{Name: "work", Facts: tool.Facts{ReplaySafe: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
					ran++
					return c.run(cancel)
				}}),
			}
			r, raised := raising(t, a.Run(ctx, left.in))
			if raised != c.raises || !errors.Is(r.err, c.fails) || ran != 1 || len(reqs()) != c.models {
				t.Errorf("raised %v, error %v, runs %d, model calls %d, want %v, %v, 1, and %d", raised, r.err, ran, len(reqs()), c.raises, c.fails, c.models)
			}
			checkBatches(t, left.store, c.batches...)
			checkOneAnswer(t, left.sessions, left.in, left.history, c.outcome)
			if final := r.result.Final; (final != nil) != (c.final != "") || final != nil && (final.Call != made("c1", "work") || text(final.Output) != "worked") {
				t.Errorf("final = %+v, want the rerun's %v", final, c.final != "")
			}
			reopened := openAnswer(t, left.sessions, left.in)
			if c.waits {
				if got := reopened.Session.Waiting(); !reflect.DeepEqual(got, named(reopened.Session, suspending(made("c1", "work")))) || len(r.result.Suspended) != 1 {
					t.Errorf("the session waits on %+v after %+v, want the call suspended", got, r.result)
				}
				return
			}
			checkOutputs(t, left.sessions, left.in, "c1 "+c.output)
			a.FinalTool = ""
			answered(t, a.Run(t.Context(), reopened))
			if ran != 1 {
				t.Errorf("the next answer ran the call again, %d runs in all, want it closed", ran)
			}
		})
	}
}

func TestAPolicyErrorOnARerunClosesTheCallAsStarted(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		calls   []protocol.FunctionCall
		outputs []string
	}{
		"ahead of one that never started": {
			calls:   []protocol.FunctionCall{made("c1", "missing"), made("c2", "work"), made("c3", "work")},
			outputs: []string{"c2 " + failedStart, "c3 " + failedNever},
		},
		"behind one that never started and shares its id": {
			calls:   []protocol.FunctionCall{made("c1", "missing"), made("c2", "work"), made("c2", "work")},
			outputs: []string{"c2 " + failedNever, "c2 " + failedStart},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			left := cutShort(t, c.calls...)
			left.then(t, left.started("c2", `{}`))
			var ran []string
			r := collect(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, MaxReruns: 1,
				Trusted: sources(tool.Tool{Name: "work", Facts: tool.Facts{ReplaySafe: true}, Run: returning("worked", &ran)}),
				Policy:  policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return "", boom }),
			}.Run(t.Context(), left.in))
			if !errors.Is(r.err, boom) || len(ran) != 0 || len(reqs()) != 0 {
				t.Errorf("error %v after %d runs and %d model calls, want %v and none", r.err, len(ran), len(reqs()), boom)
			}
			checkBatches(t, left.store, []string{"begin", "item"}, []string{"item", "item", "end"})
			checkOneAnswer(t, left.sessions, left.in, left.history, session.Failed)
			checkOutputs(t, left.sessions, left.in, append([]string{`c1 {"error":"unknown tool \"missing\"; the tools are work"}`}, c.outputs...)...)
		})
	}
}

func TestAnAnswerInsideAReplaySafeToolStartsItAgainUpToTheLimit(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "nest", `{}`}), textReply(t, "Innermost."), textReply(t, "never"))
	s, _, in := watching(t, user("hi"))
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, MaxReruns: 2, Policy: policy.Rules{{Tool: "nest", Effect: policy.Allow}}}
	var ends []error
	a.Trusted = sources(tool.Tool{Name: "nest", Facts: tool.Facts{ReplaySafe: true}, Run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
		i := len(ends)
		if i == 4 {
			return tool.Text("too deep"), nil
		}
		ends = append(ends, nil)
		ends[i] = collect(t, a.Run(ctx, agent.Answer{Session: in.Session})).err
		return tool.Text("nested"), nil
	}})
	r := collect(t, a.Run(t.Context(), in))
	if len(ends) != 3 || !errors.Is(r.err, store.ErrConflict) || !errors.Is(ends[0], store.ErrConflict) || !errors.Is(ends[1], store.ErrConflict) || ends[2] != nil {
		t.Errorf("error %v and the inner answers' %v, want three runs and only the innermost answer to succeed", r.err, ends)
	}
	if len(reqs()) != 2 {
		t.Errorf("model calls = %d, want 2", len(reqs()))
	}
	checkOutputs(t, s, in, "c1 "+interruptedTimes(3))
}

package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type collecting func(ctx context.Context, c tool.Call) (tool.Result, error)

func collector(t *testing.T, name string, do collecting) tool.Tool {
	t.Helper()
	return tool.Tool{
		Name: name, Facts: tool.Facts{ReplaySafe: true},
		Normalize: func(_ context.Context, args jsontext.Value) (jsontext.Value, error) {
			t.Error("Normalize ran, want the stored arguments taken as they are")
			return args, nil
		},
		Run: func(context.Context, tool.Call) (tool.Result, error) {
			t.Error("the tool ran again")
			return tool.Text("ran again"), nil
		},
		Collect: do,
	}
}

func TestACutOffCallIsCollectedAndNeverRunAgain(t *testing.T) {
	cases := map[string]struct {
		effect    policy.Effect
		untrusted bool
		want      string
		decided   int
		done      []bool
	}{
		"the policy allows it":     {effect: policy.Allow, want: "collected", decided: 1, done: []bool{false}},
		"the policy asks":          {effect: policy.Ask, want: "collected", decided: 1, done: []bool{false}},
		"the policy denies it":     {effect: policy.Deny, want: interrupted, decided: 1, done: []bool{true}},
		"the source isn't trusted": {effect: policy.Allow, untrusted: true, want: interrupted},
	}
	for name, c := range cases {
		for _, reruns := range []int{0, 3} {
			t.Run(fmt.Sprintf("%s, %d reruns", name, reruns), func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "Done."))
				left := cutShort(t, protocol.FunctionCall{CallID: "c1", Name: "work", Arguments: madeArgs})
				left.then(t, left.started("c1", normalArgs))
				var done []bool
				work := collector(t, "work", func(ctx context.Context, made tool.Call) (tool.Result, error) {
					if made.RunKey != "lost" || made.ID != "c1" || string(made.Arguments) != normalArgs || made.Scratch == nil {
						t.Errorf("Collect received %+v, want the cut-off run's call", made)
					}
					if err := task.Cleanup(ctx, func() {}); err != nil {
						t.Error(err)
					}
					done = append(done, ctx.Err() != nil)
					return tool.Text("collected"), nil
				})
				decided := 0
				a := agent.Agent{
					Client: client, Model: "agent", MaxCalls: 1, MaxReruns: reruns, Trusted: sources(work),
					Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
						decided++
						if string(pc.Arguments) != normalArgs {
							t.Errorf("the policy saw %s, want %s", pc.Arguments, normalArgs)
						}
						return c.effect, nil
					}),
				}
				if c.untrusted {
					a.Trusted, a.Untrusted = nil, a.Trusted
				}
				r := answered(t, a.Run(t.Context(), left.in))
				if len(r.results) != 1 || text(r.results[0]) != c.want || decided != c.decided || !slices.Equal(done, c.done) {
					t.Errorf("results %+v after %d decisions and Collects with a done ctx %v, want %s, %d, and %v", r.results, decided, done, c.want, c.decided, c.done)
				}
				checkBatches(t, left.store, []string{"begin", "item"}, []string{"item", "response", "end"})
				if len(reqs()) != 1 || len(r.calls) != 0 {
					t.Errorf("model calls %d, ToolCalls %d, want one and none", len(reqs()), len(r.calls))
				}
				checkAppended(t, left.sessions, left.in, r, left.history)
			})
		}
	}
}

func TestWhatCollectReturnsCountsAsWhatARunReturns(t *testing.T) {
	boom := errors.New("boom")
	output, end := []string{"begin", "item"}, []string{"item", "response", "end"}
	cases := map[string]struct {
		collect func(cancel func()) (tool.Result, error)
		final   string
		raises  any
		fails   error
		output  string
		waits   bool
		outcome session.Outcome
		batches [][]string
	}{
		"a result": {
			collect: func(func()) (tool.Result, error) { return tool.Text("collected"), nil },
			output:  "collected", outcome: session.Finished, batches: [][]string{output, end},
		},
		"an error": {
			collect: func(func()) (tool.Result, error) { return tool.Result{}, boom },
			output:  `{"error":"boom"}`, outcome: session.Finished, batches: [][]string{output, end},
		},
		"nothing to collect": {
			collect: func(func()) (tool.Result, error) { return tool.Result{}, tool.ErrInterrupted },
			output:  interrupted, outcome: session.Finished, batches: [][]string{output, end},
		},
		"a suspension": {
			collect: func(func()) (tool.Result, error) { return tool.Result{}, tool.ErrSuspend },
			waits:   true, outcome: session.Stopped, batches: [][]string{{"begin", "stop", "end"}},
		},
		"a panic": {
			collect: func(func()) (tool.Result, error) { panic(boom) },
			raises:  boom, output: failedStart, outcome: session.Failed, batches: [][]string{{"begin", "item", "end"}},
		},
		"an error once cancelled": {
			collect: func(cancel func()) (tool.Result, error) { cancel(); return tool.Result{}, context.Canceled },
			fails:   context.Canceled, output: cancelledStart, outcome: session.Cancelled, batches: [][]string{{"begin", "item", "end"}},
		},
		"a result though cancelled": {
			collect: func(cancel func()) (tool.Result, error) { cancel(); return tool.Text("collected"), nil },
			fails:   context.Canceled, output: "collected", outcome: session.Cancelled, batches: [][]string{output, {"end"}},
		},
		"the final tool's result": {
			collect: func(func()) (tool.Result, error) { return tool.Text("collected"), nil },
			final:   "work", output: "collected", outcome: session.Finished, batches: [][]string{{"begin", "item", "end"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			left := cutShort(t, made("c1", "work"))
			left.then(t, left.started("c1", `{}`))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			work := collector(t, "work", func(context.Context, tool.Call) (tool.Result, error) { return c.collect(cancel) })
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, FinalTool: c.final, Trusted: sources(work), Policy: policy.Rules{{Tool: "work", Effect: policy.Allow}}}
			r, raised := raising(t, a.Run(ctx, left.in))
			if raised != c.raises || !errors.Is(r.err, c.fails) {
				t.Errorf("raised %v, error %v, want %v and %v", raised, r.err, c.raises, c.fails)
			}
			checkBatches(t, left.store, c.batches...)
			checkOneAnswer(t, left.sessions, left.in, left.history, c.outcome)
			if final := r.result.Final; (final != nil) != (c.final != "") {
				t.Errorf("final = %+v, want it %v", final, c.final != "")
			}
			if !c.waits {
				checkOutputs(t, left.sessions, left.in, "c1 "+c.output)
				return
			}
			var keys []string
			work.Run = func(_ context.Context, made tool.Call) (tool.Result, error) {
				keys = append(keys, made.RunKey)
				return tool.Text("ran anew"), nil
			}
			a.Trusted = sources(work)
			next := openAnswer(t, left.sessions, left.in)
			answered(t, a.Resume(t.Context(), next, approving(t, next.Session, "c1")))
			if len(keys) != 1 || keys[0] == "lost" || keys[0] == "" {
				t.Errorf("approved, the tool ran with the keys %q, want one new key", keys)
			}
			checkOutputs(t, left.sessions, left.in, "c1 ran anew")
		})
	}
}

func TestACallIsCollectedAgainAfterEveryCrash(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	left := cutShort(t, made("c1", "work"))
	left.then(t, left.started("c1", `{}`))
	collected := 0
	crash := true
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Policy: policy.Rules{{Tool: "work", Effect: policy.Allow}}}
	a.Trusted = sources(collector(t, "work", func(context.Context, tool.Call) (tool.Result, error) {
		collected++
		if crash {
			left.store.during = func([]string) error { return errFull }
		}
		return tool.Text("collected"), nil
	}))
	for range 4 {
		left.store.during = nil
		in := openAnswer(t, left.sessions, left.in)
		if open := in.Session.Unanswered(); len(open) != 1 || open[0].State != session.CutOff || open[0].Starts != 1 || open[0].RunKey != "lost" {
			t.Fatalf("the session holds %+v, want the call as the first crash left it", open)
		}
		if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, errFull) {
			t.Fatalf("error = %v, want a crash", r.err)
		}
	}
	crash, left.store.during = false, nil
	answered(t, a.Run(t.Context(), openAnswer(t, left.sessions, left.in)))
	if collected != 5 {
		t.Errorf("the call was collected %d times, want 5", collected)
	}
	checkOutputs(t, left.sessions, left.in, "c1 collected")
}

func TestOfTwoAnswersThatCollectACallOneStoresIt(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	left := cutShort(t, made("c1", "work"))
	left.then(t, left.started("c1", `{}`))
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Policy: policy.Rules{{Tool: "work", Effect: policy.Allow}}}
	collected := 0
	a.Trusted = sources(collector(t, "work", func(context.Context, tool.Call) (tool.Result, error) {
		collected++
		if collected == 1 {
			answered(t, a.Run(t.Context(), openAnswer(t, left.sessions, left.in)))
			return tool.Text("collected late"), nil
		}
		return tool.Text("collected first"), nil
	}))
	if r := collect(t, a.Run(t.Context(), left.in)); !errors.Is(r.err, store.ErrConflict) || collected != 2 || len(reqs()) != 1 {
		t.Errorf("error %v after %d Collects and %d model calls, want a conflict, 2, and 1", r.err, collected, len(reqs()))
	}
	checkOutputs(t, left.sessions, left.in, "c1 collected first")
}

func TestACollectedFinalToolEndsTheAnswerAfterAnotherCrash(t *testing.T) {
	cases := map[string]struct {
		result tool.Result
		err    error
		models int
	}{
		"once it succeeded":         {result: tool.Text("submitted")},
		"once, with an empty text":  {},
		"but not once it failed":    {err: errors.New("boom"), models: 1},
		"but not once it was lost":  {err: tool.ErrInterrupted, models: 1},
		"but not once it suspended": {err: tool.ErrSuspend, models: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c5", "submit", `{}`}))
			left := cutShort(t, made("c1", "submit"), made("c2", "lookup"))
			left.then(t, left.started("c1", `{}`))
			submitting := tool.Tool{
				Name: "submit", Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("again"), nil },
				Collect: func(context.Context, tool.Call) (tool.Result, error) { return c.result, c.err },
			}
			a := agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submitting, lookup(new([]string))),
				Policy: policy.Rules{{Tool: "submit", Effect: policy.Allow}, {Tool: "lookup", Effect: policy.Allow}},
			}
			appends := 0
			left.store.during = func([]string) error {
				if appends++; appends > 1 {
					return errFull
				}
				return nil
			}
			if r := collect(t, a.Run(t.Context(), left.in)); !errors.Is(r.err, errFull) {
				t.Fatalf("error = %v, want a crash after the first call was collected", r.err)
			}
			left.store.during = nil
			in := openAnswer(t, left.sessions, left.in)
			if errors.Is(c.err, tool.ErrSuspend) {
				denied := []agent.Decision{{Entry: entryOf(t, in.Session, "c1")}}
				answered(t, a.Resume(t.Context(), in, denied))
			} else if r := answered(t, a.Run(t.Context(), in)); c.models == 0 {
				checkFinal(t, r.result, "c1", text(protocol.FunctionCallOutput{OutputParts: c.result.Parts}))
			}
			if len(reqs()) != c.models {
				t.Errorf("model calls = %d, want %d", len(reqs()), c.models)
			}
		})
	}
}

func TestAResumeCollectsACallBesideOneThatWaits(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	left := cutShort(t, made("c1", "wait"), made("c2", "work"), made("c3", "work"))
	left.then(t, suspending(made("c1", "wait")))
	left.then(t, left.started("c2", `{}`))
	var order []string
	suspend := false
	work := collector(t, "work", func(_ context.Context, c tool.Call) (tool.Result, error) {
		order = append(order, "collected "+c.ID)
		return tool.Text("collected"), nil
	})
	work.Normalize = nil
	work.Run = func(_ context.Context, c tool.Call) (tool.Result, error) {
		order = append(order, "ran "+c.ID)
		return tool.Text("ran"), nil
	}
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(new([]string), &suspend), work),
		Policy: policy.Rules{{Tool: "wait", Effect: policy.Allow}, {Tool: "work", Effect: policy.Allow}},
	}
	if r := collect(t, a.Run(t.Context(), left.in)); !errors.Is(r.err, agent.ErrPending) || len(order) != 0 {
		t.Fatalf("Run ended with %v after %q, want it refused first", r.err, order)
	}
	r := answered(t, a.Resume(t.Context(), left.in, approving(t, left.in.Session, "c1")))
	if want := []string{"collected c2", "ran c3"}; !slices.Equal(order, want) || len(r.results) != 3 {
		t.Errorf("the tool was used as %q with %d results, want %q and 3", order, len(r.results), want)
	}
	checkBatches(t, left.store, []string{"begin", "tool_start"}, []string{"item"}, []string{"item"}, []string{"tool_start"}, []string{"item"}, []string{"item", "response", "end"})
}

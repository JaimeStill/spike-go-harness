package agent_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type serving struct {
	cleaned int
	usable  bool
	kept    context.Context
	panics  any
	onClean func()
}

func (s *serving) tool() tool.Tool {
	return tool.Tool{Name: "serve", Facts: tool.Facts{ReadOnly: true}, Run: func(ctx context.Context, c tool.Call) (tool.Result, error) {
		s.kept = ctx
		return tool.Text("serving"), task.Cleanup(ctx, func() {
			synctest.Wait()
			_, err := c.Scratch.Stat(".")
			s.usable = err == nil
			if s.onClean != nil {
				s.onClean()
			}
			s.cleaned++
			if s.panics != nil {
				panic(s.panics)
			}
		})
	}}
}

func taskAtCallTwo(release <-chan struct{}) []hook.Hooks {
	return beforeModel(func(ctx context.Context, call int) ([]protocol.Item, error) {
		if call != 2 {
			return nil, nil
		}
		return nil, task.Start(ctx, "t", until(release))
	})
}

func TestEveryWayOutOfAnAnswerWaitsForItsCleanups(t *testing.T) {
	boom := errors.New("boom")
	failing := func(f func()) func(*agent.Agent, *agent.Answer, func()) {
		return func(a *agent.Agent, _ *agent.Answer, _ func()) {
			a.Hooks = beforeModel(func(_ context.Context, call int) ([]protocol.Item, error) {
				if call == 2 {
					f()
					return nil, boom
				}
				return nil, nil
			})
		}
	}
	cases := map[string]struct {
		second func(*testing.T) aitest.Reply
		adjust func(a *agent.Agent, in *agent.Answer, cancel func())
		panics any
		waits  bool
		leave  string
		want   session.Outcome
		raises any
		fails  bool
		last   []string
	}{
		"an answer": {want: session.Finished, last: []string{"item", "response", "end"}},
		"an asked call": {
			second: func(t *testing.T) aitest.Reply { return toolReply(t, call{"c2", "fetch", `{}`}) },
			want:   session.Stopped, last: []string{"stop", "end"},
		},
		"its final tool": {
			second: func(t *testing.T) aitest.Reply { return toolReply(t, call{"c2", "submit", `{}`}) },
			adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) { a.FinalTool = "submit" },
			want:   session.Finished, last: []string{"item", "end"},
		},
		"a task that ends last": {waits: true, want: session.Finished, last: []string{"end"}},
		"MaxCalls": {
			adjust: func(a *agent.Agent, _ *agent.Answer, _ func()) { a.MaxCalls = 1 },
			want:   session.Failed, fails: true, last: []string{"item", "end"},
		},
		"an error": {adjust: failing(func() {}), want: session.Failed, fails: true, last: []string{"end"}},
		"a panic":  {adjust: failing(func() { panic(boom) }), want: session.Failed, raises: boom, last: []string{"end"}},
		"Goexit":   {adjust: failing(runtime.Goexit), want: session.Failed, fails: true, last: []string{"end"}},
		"a cancel": {
			adjust: func(a *agent.Agent, _ *agent.Answer, cancel func()) {
				a.Hooks = beforeModel(func(_ context.Context, call int) ([]protocol.Item, error) {
					if call == 2 {
						cancel()
					}
					return nil, nil
				})
			},
			want: session.Cancelled, fails: true, last: []string{"end"},
		},
		"a break":                       {leave: "turn 1", want: session.Cancelled, last: []string{"end"}},
		"a cleanup's panic":             {panics: "cleanup", want: session.Failed, raises: "cleanup", last: []string{"end"}},
		"a panic and a cleanup's after": {adjust: failing(func() { panic(boom) }), panics: "cleanup", want: session.Failed, raises: boom, last: []string{"end"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			second := aitest.Reply(textReply(t, "Done."))
			if c.second != nil {
				second = c.second(t)
			}
			url, _ := endpoint(t, toolReply(t, call{"c1", "serve", `{}`}), second)
			synctest.Test(t, func(t *testing.T) {
				s, w, in := watching(t, user("hi"))
				in.Input = []protocol.Item{user("input")}
				served := &serving{panics: c.panics}
				a := agent.Agent{Client: dial(t, url, nil), Model: "agent", MaxCalls: 3, Trusted: sources(
					served.tool(), fetch(new([]string), tool.Facts{}), submit(new([]string)),
				)}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if c.adjust != nil {
					c.adjust(&a, &in, cancel)
				}
				release := make(chan struct{})
				if c.waits {
					a.Hooks = taskAtCallTwo(release)
				}
				atEnd := -1
				w.during = func(batch []string) error {
					if endsIn(batch) {
						atEnd = served.cleaned
					}
					return nil
				}
				r, raised := raising(t, handling(leavingAt(c.leave, a.Run(ctx, in)), func(e agent.Event) {
					switch e.(type) {
					case agent.Waiting:
						close(release)
					case agent.AnswerEnd:
						if served.cleaned != 1 {
							t.Error("AnswerEnd was yielded before the cleanup had returned")
						}
					}
				}))
				if raised != c.raises || (r.err != nil) != c.fails {
					t.Errorf("raised %v, error %v, want %v and an error %v", raised, r.err, c.raises, c.fails)
				}
				if served.cleaned != 1 || atEnd != 1 || !served.usable {
					t.Errorf("the cleanup returned %d times, %d before the End, its scratch open %v, want once, once, and true", served.cleaned, atEnd, served.usable)
				}
				checkOneAnswer(t, s, in, 1, c.want)
				if got := w.batches[len(w.batches)-1]; !slices.Equal(got, c.last) {
					t.Errorf("the last append is %q, want %q", got, c.last)
				}
				if err := task.Cleanup(served.kept, func() { t.Error("a refused cleanup ran") }); err == nil {
					t.Error("a cleanup was taken after the answer had ended")
				}
			})
		})
	}
}

func TestAnAnswerCancelledAsItsCleanupsRunIsCancelled(t *testing.T) {
	for name, tasks := range map[string]bool{"a shared End": false, "an End of its own": true} {
		t.Run(name, func(t *testing.T) {
			url, _ := endpoint(t, toolReply(t, call{"c1", "serve", `{}`}), textReply(t, "Done."))
			synctest.Test(t, func(t *testing.T) {
				s, _, in := watching(t, user("hi"))
				in.Input = []protocol.Item{user("input")}
				release := make(chan struct{})
				var hooks []hook.Hooks
				if tasks {
					hooks = taskAtCallTwo(release)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				served := &serving{onClean: cancel}
				r := collect(t, handling(agent.Agent{Hooks: hooks, Client: dial(t, url, nil), Model: "agent", MaxCalls: 3, Trusted: sources(served.tool())}.Run(ctx, in), func(e agent.Event) {
					if _, ok := e.(agent.Waiting); ok {
						close(release)
					}
				}))
				if !errors.Is(r.err, context.Canceled) || served.cleaned != 1 {
					t.Errorf("error %v with %d cleanups, want the cancel and one", r.err, served.cleaned)
				}
				checkOneAnswer(t, s, in, 1, session.Cancelled)
				if got := in.Session.Items(); len(got) != 5 {
					t.Errorf("the session holds %d items, want the reply stored too", len(got))
				}
			})
		})
	}
}

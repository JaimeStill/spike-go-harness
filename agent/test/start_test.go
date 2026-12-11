package agent_test

import (
	"context"
	"errors"
	"testing"

	"github.com/JaimeStill/spike-go-harness/agent"
)

func TestEveryAnswerStartsWithHowItBegan(t *testing.T) {
	noTasks := func(context.Context) error { return nil }
	waitingOn := func(t *testing.T) agent.Answer {
		c := cutShort(t, made("c1", "lookup"))
		c.then(t, suspending(made("c1", "lookup")))
		return c.in
	}
	cases := map[string]struct {
		answer func(t *testing.T, a agent.Agent) events
		want   agent.AnswerStart
	}{
		"Run": {
			answer: func(t *testing.T, a agent.Agent) events { return a.Run(t.Context(), hi(t)) },
			want:   agent.AnswerStart{Method: agent.MethodRun},
		},
		"Run, unfinished": {
			answer: func(t *testing.T, a agent.Agent) events {
				return a.Run(t.Context(), cutShort(t, made("c1", "lookup")).in)
			},
			want: agent.AnswerStart{Method: agent.MethodRun, Unfinished: true},
		},
		"Await": {
			answer: func(t *testing.T, a agent.Agent) events { return a.Await(t.Context(), hi(t), noTasks) },
			want:   agent.AnswerStart{Method: agent.MethodAwait},
		},
		"Await, unfinished": {
			answer: func(t *testing.T, a agent.Agent) events {
				return a.Await(t.Context(), cutShort(t, made("c1", "lookup")).in, noTasks)
			},
			want: agent.AnswerStart{Method: agent.MethodAwait, Unfinished: true},
		},
		"Resume": {
			answer: func(t *testing.T, a agent.Agent) events {
				in := unanswered(t, made("c1", "lookup"))
				return a.Resume(t.Context(), in, approving(t, in.Session, "c1"))
			},
			want: agent.AnswerStart{Method: agent.MethodResume},
		},
		"Resume, unfinished": {
			answer: func(t *testing.T, a agent.Agent) events {
				in := waitingOn(t)
				return a.Resume(t.Context(), in, approving(t, in.Session, "c1"))
			},
			want: agent.AnswerStart{Method: agent.MethodResume, Unfinished: true},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			r := answered(t, c.answer(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)))}))
			if got, ok := r.events[0].(agent.AnswerStart); !ok || got != c.want {
				t.Errorf("the first event = %+v, want %+v", r.events[0], c.want)
			}
		})
	}
}

func TestAnAnswerRefusedBeforeItBeginsHasNoStart(t *testing.T) {
	waits := made("c1", "lookup")
	cases := map[string]struct {
		answer func(t *testing.T, a agent.Agent) events
		want   error
	}{
		"Run, a call awaits a decision": {
			answer: func(t *testing.T, a agent.Agent) events { return a.Run(t.Context(), unanswered(t, waits)) },
			want:   agent.ErrPending,
		},
		"Await, a call awaits a decision": {
			answer: func(t *testing.T, a agent.Agent) events {
				return a.Await(t.Context(), unanswered(t, waits), func(context.Context) error { return nil })
			},
			want: agent.ErrPending,
		},
		"Resume, nothing pending": {
			answer: func(t *testing.T, a agent.Agent) events { return a.Resume(t.Context(), hi(t), nil) },
			want:   agent.ErrNothingPending,
		},
		"Resume, a call undecided": {
			answer: func(t *testing.T, a agent.Agent) events { return a.Resume(t.Context(), unanswered(t, waits), nil) },
			want:   agent.ErrDecisions,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			r := collect(t, c.answer(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(new([]string)))}))
			if !errors.Is(r.err, c.want) || len(r.events) != 0 || len(reqs()) != 0 {
				t.Errorf("error %v after events %q and %d model calls, want %v alone", r.err, kinds(r), len(reqs()), c.want)
			}
		})
	}
}

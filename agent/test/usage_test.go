package agent_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func tokens(input, output int) protocol.Usage {
	return protocol.Usage{InputTokens: input, OutputTokens: output, TotalTokens: input + output}
}

func replies(n int) protocol.Usage { return tokens(10*n, 5*n) }

func handing(at int, used ...hook.Usage) hook.Hooks {
	return hook.Hooks{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) (hook.Added, error) {
		if call != at {
			return hook.Added{}, nil
		}
		return hook.Added{Items: handoff(), Usage: used}, nil
	}}
}

func handoff() []protocol.Item {
	return []protocol.Item{made("handoff", "see"), protocol.FunctionCallOutput{CallID: "handoff", Output: "a cat"}}
}

func checkUsage(t *testing.T, what string, got, want compact.Totals) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s used %+v, want %+v", what, got, want)
	}
}

func lastUsage(s *session.Session) compact.Totals {
	entries, _ := s.LastAnswer()
	return compact.Total(entries...)
}

func TestAnAnswersUsageRunsAcrossItsStopsAndEndsWithIt(t *testing.T) {
	client, _ := serve(t,
		toolReply(t, call{"c1", "fetch", `{}`}), toolReply(t, call{"c2", "fetch", `{}`}), textReply(t, "Done."), textReply(t, "Again."),
	)
	var fetched []string
	a := fetching(client, &fetched)
	a.Hooks = []hook.Hooks{handing(1, hook.Usage{Model: "vision", Tokens: tokens(7, 3)})}
	in := hi(t)
	steps := []struct {
		what string
		run  func() events
		end  session.Outcome
		want compact.Totals
	}{
		{"the stopped answer", func() events { return a.Run(t.Context(), in) }, session.Stopped, compact.Totals{served: replies(1), "vision": tokens(7, 3)}},
		{"the answer stopped again", func() events { return a.Resume(t.Context(), in, approving(t, in.Session, "c1")) }, session.Stopped, compact.Totals{served: replies(2), "vision": tokens(14, 6)}},
		{"the resumed answer", func() events { a.Hooks = nil; return a.Resume(t.Context(), in, approving(t, in.Session, "c2")) }, session.Finished, compact.Totals{served: replies(3), "vision": tokens(14, 6)}},
		{"the next answer", func() events {
			next := in
			next.Input = []protocol.Item{user("And?")}
			return a.Run(t.Context(), next)
		}, session.Finished, compact.Totals{served: replies(1)}},
	}
	for _, step := range steps {
		r := answered(t, step.run())
		if r.end.Outcome != step.end {
			t.Errorf("%s ended %s, want %s", step.what, r.end.Outcome, step.end)
		}
		checkUsage(t, step.what, r.end.Usage, step.want)
		checkUsage(t, "as stored, "+step.what, lastUsage(in.Session), step.want)
	}
}

func TestAFailedAndACancelledAnswersEndHoldsItsUsage(t *testing.T) {
	cases := map[string]struct {
		run     func(cancel func()) error
		outcome session.Outcome
	}{
		"failed":    {nil, session.Failed},
		"cancelled": {func(cancel func()) error { cancel(); return nil }, session.Cancelled},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "look", `{}`}), failedCall(), textReply(t, "Done."))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			look := tool.Tool{Name: "look", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
				if c.run != nil {
					return tool.Text("seen"), c.run(cancel)
				}
				return tool.Text("seen"), nil
			}}
			in := hi(t)
			a := agent.Agent{
				Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look),
				Hooks: []hook.Hooks{handing(1, hook.Usage{Model: "vision", Tokens: tokens(7, 3)})},
			}
			r := collect(t, a.Run(ctx, in))
			if r.err == nil || r.end.Outcome != c.outcome || !reflect.DeepEqual(r.end.Result, agent.Result{}) {
				t.Errorf("the answer ended %s with %+v and the error %v, want %s with no result and an error", r.end.Outcome, r.end.Result, r.err, c.outcome)
			}
			checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: replies(1), "vision": tokens(7, 3)})
			if c.run != nil {
				return
			}
			next := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
			checkUsage(t, "the next answer", next.end.Usage, compact.Totals{served: replies(1)})
		})
	}
}

func TestAnAnswersUsageRunsAcrossProcesses(t *testing.T) {
	cases := map[string]struct {
		replies []aitest.Reply
		first   []answering
		approve []string
		want    int
	}{
		"killed between turns": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}), textReply(t, "Done.")},
			first:   []answering{{Hold: betweenTurns}}, want: 2,
		},
		"killed in an approved call after a stop": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "asked-safe", `{}`}), toolReply(t, call{"c2", "look", `{}`}), textReply(t, "Done.")},
			first:   []answering{{}, {Approve: []string{"c1"}, Hold: "asked-safe"}}, want: 3,
		},
		"stopped": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "asked-safe", `{}`}), textReply(t, "Done.")},
			first:   []answering{{}}, approve: []string{"c1"}, want: 2,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, scratch := t.TempDir(), t.TempDir()
			sessions := session.Sessions{Streams: jsonltest.Open(t, dir).Streams(), ScratchDir: scratch}
			url, _ := endpoint(t, c.replies...)
			id, runs := create(t, sessions).ID(), filepath.Join(t.TempDir(), "runs")
			input := "hi"
			for i, a := range c.first {
				a.URL, a.Scratch, a.Runs, a.Session, a.Process, a.Input = url, scratch, runs, id, i+1, input
				runChild(t, dir, a)
				input = ""
			}
			last := answering{Runs: runs, Process: len(c.first) + 1}.agent(dial(t, url, nil))
			in := agent.Answer{Session: open(t, sessions, id)}
			seq := last.Run(t.Context(), in)
			if c.approve != nil {
				seq = last.Resume(t.Context(), in, approving(t, in.Session, c.approve...))
			}
			r := answered(t, seq)
			checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: replies(c.want)})
			checkUsage(t, "as stored, the answer", lastUsage(open(t, sessions, id)), compact.Totals{served: replies(c.want)})
		})
	}
}

func TestAnAnswerFromAnEarlierEntryCountsItsOwnUsageAlone(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done."))
	in := hi(t)
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)))}
	r := answered(t, a.Run(t.Context(), in))
	checkUsage(t, "the first answer", r.end.Usage, compact.Totals{served: replies(2)})
	output := slices.IndexFunc(r.stored, func(e session.Entry) bool {
		item, _ := e.Data.(session.Item)
		_, ok := item.Item.(protocol.FunctionCallOutput)
		return ok
	})
	if err := in.Session.Move(t.Context(), r.stored[output].ID); err != nil {
		t.Fatal(err)
	}
	r = answered(t, a.Run(t.Context(), in))
	checkUsage(t, "the answer on another branch", r.end.Usage, compact.Totals{served: replies(1)})
	checkUsage(t, "as stored, the answer on another branch", lastUsage(in.Session), compact.Totals{served: replies(1)})
}

func TestAHooksUsageIsStoredAfterItsItemsAndNotSent(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	_, w, in := watching(t, user("hi"))
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Hooks: []hook.Hooks{
		handing(1, hook.Usage{Model: "vision", Tokens: tokens(7, 3)}, hook.Usage{Model: "audio", Tokens: tokens(2, 1)}),
	}}.Run(t.Context(), in))
	checkBatches(t, w, []string{"begin", "item", "item", "usage", "usage"}, []string{"item", "response", "end"})
	var got []session.Data
	for _, e := range r.stored[3:5] {
		got = append(got, e.Data)
	}
	if want := []session.Data{session.Usage{Model: "vision", Tokens: tokens(7, 3)}, session.Usage{Model: "audio", Tokens: tokens(2, 1)}}; !reflect.DeepEqual(got, want) {
		t.Errorf("stored %+v, want %+v", got, want)
	}
	if n := len(reqs()[0].Messages); n != 3 {
		t.Errorf("the model was sent %d messages, want the person's, the call, and its output", n)
	}
	if in := r.turns[0].Input; len(in) != 2 {
		t.Errorf("the turn's input is %+v, want the hook's items alone", in)
	}
}

func TestAFailedHooksUsageIsNotStored(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	boom := errors.New("boom")
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Hooks: []hook.Hooks{
		{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) {
			return hook.Added{Items: handoff(), Usage: []hook.Usage{{Model: "vision", Tokens: tokens(7, 3)}}}, boom
		}},
	}}.Run(t.Context(), hi(t)))
	if !errors.Is(r.err, boom) || len(r.stored) != 0 {
		t.Errorf("error %v after %d entries, want the hook's and none", r.err, len(r.stored))
	}
	checkUsage(t, "the answer", r.end.Usage, compact.Totals{})
}

func TestAfterACrashAHandoffsUsageIsNotTakenForAReply(t *testing.T) {
	used := session.Usage{Model: "vision", Tokens: tokens(7, 3)}
	replied := session.Response{Call: 1, Model: served, Usage: replies(1)}
	lookedUp := []session.Data{session.Item{Item: made("c1", "lookup")}, replied}
	cases := map[string]struct {
		left  []session.Data
		final bool
		calls int
		want  compact.Totals
	}{
		"after the first call's handoff": {
			append(data(handoff()...), used), false, 1, compact.Totals{served: replies(1), "vision": tokens(7, 3)},
		},
		"after a later call's handoff": {
			slices.Concat(lookedUp, data(protocol.FunctionCallOutput{CallID: "c1", Output: "found"}), data(handoff()...), []session.Data{used}),
			false, 1, compact.Totals{served: replies(2), "vision": tokens(7, 3)},
		},
		"after a handoff that follows a reply": {
			slices.Concat(data(user("sent mid-answer")), []session.Data{replied}, data(handoff()...), []session.Data{used}),
			false, 1, compact.Totals{served: replies(2), "vision": tokens(7, 3)},
		},
		"after usage that came with no items": {
			[]session.Data{used}, false, 1, compact.Totals{served: replies(1), "vision": tokens(7, 3)},
		},
		"after a reply, then usage that came with no items": {
			[]session.Data{replied, used}, false, 0, compact.Totals{served: replies(1), "vision": tokens(7, 3)},
		},
		"after a handoff, with a final tool": {
			append(data(handoff()...), used), true, 1, compact.Totals{served: replies(1), "vision": tokens(7, 3)},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			reply := textReply(t, "Done.")
			if c.final {
				reply = toolReply(t, call{"c9", "submit", `{}`})
			}
			client, reqs := serve(t, reply)
			s, _, in := watching(t, user("hi"))
			add(t, in.Session, append([]session.Data{session.Begin{}}, c.left...)...)
			in.Session = open(t, s, in.Session.ID())
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(submit(new([]string)))}
			if c.final {
				a.FinalTool = "submit"
			}
			r := answered(t, a.Run(t.Context(), in))
			if len(reqs()) != c.calls || r.end.Outcome != session.Finished || in.Session.Unfinished() {
				t.Errorf("%d model calls, ended %s, unfinished %v, want %d and the answer finished", len(reqs()), r.end.Outcome, in.Session.Unfinished(), c.calls)
			}
			checkUsage(t, "the answer", r.end.Usage, c.want)
		})
	}
}

func TestUsageWithNoItemsIsNoInputToAnAnswerThatWasDone(t *testing.T) {
	for _, crashes := range []bool{false, true} {
		client, reqs := serve(t, textReply(t, "never"))
		s, w, in := watching(t, user("hi"))
		add(t, in.Session, session.Begin{}, session.Response{Call: 1, Model: served, Usage: replies(1)})
		in.Session = open(t, s, in.Session.ID())
		w.batches = nil
		a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Hooks: []hook.Hooks{
			{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) {
				return hook.Added{Usage: []hook.Usage{{Model: "vision", Tokens: tokens(7, 3)}}}, nil
			}},
		}}
		want, spent := [][]string{{"usage"}, {"begin", "end"}}, tokens(7, 3)
		if crashes {
			w.during = func(batch []string) error {
				if endsIn(batch) {
					return errFull
				}
				return nil
			}
			if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, errFull) {
				t.Fatalf("error = %v, want the full disk's", r.err)
			}
			w.during = nil
			in.Session = open(t, s, in.Session.ID())
			want, spent = slices.Insert(want, 0, []string{"usage"}), tokens(14, 6)
		}
		r := answered(t, a.Run(t.Context(), in))
		if len(reqs()) != 0 || r.result.Response != nil {
			t.Errorf("%d model calls and the response %+v, want none", len(reqs()), r.result.Response)
		}
		checkBatches(t, w, want...)
		checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: replies(1), "vision": spent})
	}
}

func TestRepliesThatNameNoModelAreCountedUnderTheRequests(t *testing.T) {
	unnamed := func(r aitest.RawReply) aitest.RawReply {
		for i := range r.Frames {
			r.Frames[i].Data = strings.ReplaceAll(r.Frames[i].Data, served, "")
		}
		return r
	}
	client, _ := route(t, scripted(unnamed(textReply(t, "Done."))), func(n int, _ aitest.ChatRequest) aitest.Reply { return unnamed(summed(t, n)) })
	s, _, in := watching(t)
	in = past(t, s, in)
	r := answered(t, agent.Agent{Client: client, Model: "configured", MaxCalls: 1, Compaction: small}.Run(t.Context(), in))
	var models []string
	for _, e := range in.Session.Branch() {
		switch data := e.Data.(type) {
		case session.Response:
			models = append(models, "response "+data.Model)
		case session.Usage:
			models = append(models, "usage "+data.Model)
		}
	}
	if want := []string{"usage configured", "response configured"}; len(models) < 2 || !slices.Equal(models[len(models)-2:], want) {
		t.Errorf("the session ends with the models %q, want %q", models, want)
	}
	spent := replies(1)
	spent.InputTokens, spent.OutputTokens, spent.TotalTokens = spent.InputTokens+1_000, spent.OutputTokens+1, spent.TotalTokens+1
	checkUsage(t, "the answer", r.end.Usage, compact.Totals{"configured": spent})
}

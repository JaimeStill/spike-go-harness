package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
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

type watched struct {
	store.Streams
	batches [][]string
	confirm func()
	during  func(batch []string) error
	after   func(batch []string) error
}

func (w *watched) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	var batch []string
	for _, r := range records {
		batch = append(batch, strings.TrimPrefix(r.Kind, "session/"))
	}
	if len(batch) == 0 && w.confirm != nil {
		w.confirm()
	}
	if len(batch) > 0 && w.during != nil {
		if err := w.during(batch); err != nil {
			return 0, err
		}
	}
	at, err := w.Streams.Append(ctx, stream, at, records...)
	if err == nil && len(batch) > 0 {
		w.batches = append(w.batches, batch)
		if w.after != nil {
			err = w.after(batch)
		}
	}
	return at, err
}

func watching(t *testing.T, items ...protocol.Item) (session.Sessions, *watched, agent.Answer) {
	t.Helper()
	s := inMemory(t)
	w := &watched{Streams: s.Streams}
	s.Streams = w
	in := agent.Answer{Session: create(t, s, items...)}
	w.batches = nil
	return s, w, in
}

func isTurn(batch []string) bool { return slices.Contains(batch, "response") }

func checkBatches(t *testing.T, w *watched, want ...[]string) {
	t.Helper()
	if !reflect.DeepEqual(w.batches, want) {
		t.Errorf("appends = %q, want %q", w.batches, want)
	}
}

func checkHolds(t *testing.T, s session.Sessions, id string, want ...string) {
	t.Helper()
	if got := texts(open(t, s, id).Items()); !slices.Equal(got, want) {
		t.Errorf("the stored session holds %q, want %q", got, want)
	}
}

func checkAppended(t *testing.T, s session.Sessions, in agent.Answer, r record, history int) {
	t.Helper()
	if got := in.Session.Branch()[history:]; !reflect.DeepEqual(r.stored, got) {
		t.Errorf("Appended held %+v, want what the session does, %+v", r.stored, got)
	}
	if got := open(t, s, in.Session.ID()).Branch()[history:]; !reflect.DeepEqual(r.stored, got) {
		t.Errorf("Appended held %+v, want what the store does, %+v", r.stored, got)
	}
}

func failedCall() aitest.RawReply {
	return aitest.RawReply{Status: http.StatusInternalServerError, Body: []byte(`{"error":{"message":"down"}}`)}
}

func TestInputIsStoredAheadOfTheHooksItemsAndAFailedCallLosesNone(t *testing.T) {
	client, reqs := serve(t, failedCall(), textReply(t, "Done."))
	s, w, in := watching(t, user("hi"))
	in.Input = []protocol.Item{user("input")}
	before := func(context.Context, int) ([]protocol.Item, error) { return []protocol.Item{user("queued")}, nil }
	a := agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1}
	r := collect(t, a.Await(t.Context(), in, starting("child", func(context.Context) []protocol.Item {
		return []protocol.Item{user("result")}
	})))
	if got := kinds(r); r.err == nil || len(reqs()) != 1 || !slices.Equal(got[len(got)-3:], []string{"appended 3", "appended 1", "answer failed"}) {
		t.Fatalf("error %v after %q and %d model calls, want the call's failure after the Appendeds of its input, its hook's items, and its End, and the answer's end", r.err, got, len(reqs()))
	}
	checkBatches(t, w, []string{"begin", "item", "item"}, []string{"item"}, []string{"end"})
	checkAppended(t, s, in, r, 1)
	checkHolds(t, s, in.Session.ID(), "hi", "result", "input", "queued")
	var given []string
	for _, e := range in.Session.Branch() {
		if item, ok := e.Data.(session.Item); ok && item.Input {
			given = append(given, texts([]protocol.Item{item.Item})...)
		}
	}
	if !slices.Equal(given, []string{"input"}) {
		t.Errorf("the session says that %q were the answer's input, want its input alone, not the task's item or the hook's", given)
	}

	a.Hooks = nil
	again := answered(t, a.Run(t.Context(), agent.Answer{Session: open(t, s, in.Session.ID())}))
	if got, want := kinds(again), []string{"start run", "appended 1", "model 1", "appended 3", "turn 1", "answer"}; !slices.Equal(got, want) {
		t.Errorf("events with no new input = %q, want %q", got, want)
	}
	var sent []string
	for _, m := range reqs()[1].Messages {
		sent = append(sent, m.Text)
	}
	if want := []string{"hi", "result", "input", "queued"}; !slices.Equal(sent, want) {
		t.Errorf("running again sent %q, want %q once", sent, want)
	}
}

func TestInputIsStoredAheadOfTheFirstCallAlone(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done."))
	s, w, in := watching(t)
	in.Input = []protocol.Item{user("input")}
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)))}.Run(t.Context(), in))
	checkBatches(t, w, []string{"begin", "item"}, []string{"item", "response"}, []string{"tool_start"}, []string{"item"}, []string{"item", "response", "end"})
	checkAppended(t, s, in, r, 0)
	if got := texts(r.turns[0].Input); !slices.Equal(got, []string{"input"}) || len(r.turns[1].Input) != 0 {
		t.Errorf("the turns' inputs = %q and %d items, want the input, then none", got, len(r.turns[1].Input))
	}
}

func TestAnAnswerThatEndsBeforeAModelCallStoresNoInput(t *testing.T) {
	suspend := true
	waits := protocol.FunctionCall{CallID: "c1", Name: "wait", Arguments: `{}`}
	cases := map[string]struct {
		start   func(agent.Agent, agent.Answer) iter.Seq2[agent.Event, error]
		waiting bool
		batches [][]string
	}{
		"an await has nothing to deliver": {
			start: func(a agent.Agent, in agent.Answer) iter.Seq2[agent.Event, error] {
				return a.Await(t.Context(), in, func(context.Context) error { return nil })
			},
		},
		"a resumed call is suspended again": {
			start: func(a agent.Agent, in agent.Answer) iter.Seq2[agent.Event, error] {
				return a.Resume(t.Context(), in, approving(t, in.Session, "c1"))
			},
			waiting: true,
			batches: [][]string{{"begin", "tool_start"}, {"stop", "end"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			_, w, in := watching(t, user("hi"))
			if c.waiting {
				add(t, in.Session, session.Item{Item: waits}, suspending(waits))
				w.batches = nil
			}
			in.Input = []protocol.Item{user("input")}
			r := collect(t, c.start(agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(new([]string), &suspend))}, in))
			if r.err != nil || len(reqs()) != 0 {
				t.Errorf("error %v after %d model calls, want no error and none", r.err, len(reqs()))
			}
			checkBatches(t, w, c.batches...)
		})
	}
}

func TestABatchThatDoesNotAnswerItsOwnCallIsRefusedAndTheBatchesBeforeItStay(t *testing.T) {
	open := protocol.FunctionCall{CallID: "c9", Name: "lookup", Arguments: `{}`}
	answer := protocol.FunctionCallOutput{CallID: "c9", Output: "found"}
	returning := func(items ...protocol.Item) hook.Hooks {
		return hook.Hooks{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) {
			return hook.Added{Items: items}, nil
		}}
	}
	cases := map[string]struct {
		input   []protocol.Item
		hooks   []hook.Hooks
		batches [][]string
	}{
		"Input":                            {input: []protocol.Item{user("input"), open}},
		"Input that a hook answers":        {input: []protocol.Item{open}, hooks: []hook.Hooks{returning(answer)}},
		"the first hook":                   {hooks: []hook.Hooks{returning(user("queued"), open)}},
		"a hook after Input":               {input: []protocol.Item{user("input")}, hooks: []hook.Hooks{returning(open)}, batches: [][]string{{"begin", "item"}, {"end"}}},
		"a hook that the next one answers": {hooks: []hook.Hooks{returning(user("queued")), returning(open), returning(answer)}, batches: [][]string{{"begin", "item"}, {"end"}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			s, w, in := watching(t, user("hi"))
			in.Input = c.input
			r := collect(t, agent.Agent{Hooks: c.hooks, Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
			if r.err == nil || !strings.Contains(r.err.Error(), `call "c9" of tool lookup`) || len(reqs()) != 0 {
				t.Errorf("error %v after %d model calls, want one naming c9 after none", r.err, len(reqs()))
			}
			checkBatches(t, w, c.batches...)
			if len(c.batches) > 0 {
				checkOneAnswer(t, s, in, 1, session.Failed)
			}
		})
	}
}

func TestAnAnswerCutOffBetweenItsInputsAppendsIsTakenUp(t *testing.T) {
	histories := map[string][]session.Data{
		"a new session": data(user("hi")),
		"a session whose last reply was complete": append([]session.Data{session.Item{Item: user("hi")}, session.Begin{}}, replied("Hello.")...),
	}
	cuts := map[string]struct {
		after  int
		stored []string
	}{
		"after the input":              {after: 1, stored: []string{"input"}},
		"after the first hook's items": {after: 2, stored: []string{"input", "first"}},
		"after the last hook's items":  {after: 3, stored: []string{"input", "first", "second"}},
	}
	for history, held := range histories {
		for cut, c := range cuts {
			t.Run(history+" "+cut, func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "Done."))
				s, w, in := watching(t)
				add(t, in.Session, held...)
				w.batches = nil
				before := texts(in.Session.Items())
				in.Input = []protocol.Item{user("input")}
				ctx, die := context.WithCancel(t.Context())
				defer die()
				w.during = func([]string) error {
					if len(w.batches) == c.after {
						return errFull
					}
					return nil
				}
				w.after = func([]string) error {
					if len(w.batches) == c.after {
						die()
					}
					return nil
				}
				returning := func(text string) hook.Hooks {
					return hook.Hooks{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) {
						return hook.Added{Items: []protocol.Item{user(text)}}, nil
					}}
				}
				a := agent.Agent{Hooks: []hook.Hooks{returning("first"), returning("second")}, Client: client, Model: "agent", MaxCalls: 1}
				collect(t, a.Run(ctx, in))
				w.during, w.after = nil, nil
				left := agent.Answer{Session: open(t, s, in.Session.ID())}
				want := slices.Concat(before, c.stored)
				if got := texts(left.Session.Items()); !left.Session.Unfinished() || !slices.Equal(got, want) || len(reqs()) != 0 {
					t.Fatalf("unfinished %v, holding %q after %d model calls, want it unfinished with %q after none", left.Session.Unfinished(), got, len(reqs()), want)
				}
				a.Hooks = nil
				answered(t, a.Run(t.Context(), left))
				if len(reqs()) != 1 {
					t.Fatalf("model calls = %d, want one for the stored input", len(reqs()))
				}
				var sent []string
				for _, m := range reqs()[0].Messages {
					sent = append(sent, m.Text)
				}
				if !slices.Equal(sent, want) {
					t.Errorf("sent %q, want %q, the input once", sent, want)
				}
				checkHolds(t, s, left.Session.ID(), append(want, "Done.")...)
			})
		}
	}
}

func TestATurnIsStoredStepByStepInOrder(t *testing.T) {
	client, _ := serve(t, reply(t, "tool_calls", "Working.",
		call{"c1", "fetch", `{"target":"a"}`},
		call{"c2", "lookup", `{"q":`},
		call{"c3", "wait", `{}`},
		call{"c4", "lookup", `{"q":"x"}`},
	))
	s, w, in := watching(t, user("hi"))
	suspend := true
	a := fetching(client, new([]string))
	a.Trusted = append(a.Trusted, sources(lookup(new([]string)), waiting(new([]string), &suspend))...)
	r := answered(t, a.Run(t.Context(), in))
	want := []string{
		"start run", "appended 1", "model 1", "appended 6", "call c1", "appended 1", "call c2", "appended 1", "result c2",
		"call c3", "appended 1", "call c4", "appended 1", "appended 2", "result c4", "turn 1", "answer",
	}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	checkBatches(t, w,
		[]string{"begin"}, []string{"item", "item", "item", "item", "item", "response"},
		[]string{"stop"}, []string{"item"}, []string{"tool_start"}, []string{"stop"}, []string{"tool_start"}, []string{"item", "end"},
	)
	checkAppended(t, s, in, r, 1)
	turn := r.turns[0]
	entries := map[string]string{}
	var stored []session.Data
	for _, e := range r.stored {
		if item, ok := e.Data.(session.Item); ok {
			if fc, ok := item.Item.(protocol.FunctionCall); ok {
				entries[fc.CallID] = e.ID
			}
		}
		if start, ok := e.Data.(session.ToolStart); ok {
			start.RunKey = ""
			e.Data = start
		}
		stored = append(stored, e.Data)
	}
	started := func(id, args string) session.Data {
		return session.ToolStart{Entry: entries[id], Arguments: jsontext.Value(args)}
	}
	answers := func(id string, i int) session.Data {
		return session.Item{Item: turn.ToolOutputs[i], Answers: entries[id]}
	}
	steps := append([]session.Data{session.Begin{}}, data(turn.Output...)...)
	steps = append(steps, session.Response{Call: 1, Model: served, Usage: turn.Usage, Took: turn.Took},
		session.Stop{Pending: turn.Pending}, answers("c2", 0),
		started("c3", `{}`), session.Stop{Pending: turn.Pending, Suspended: []session.Suspended{{Entry: entries["c3"], Call: turn.Suspended[0].Call}}},
		started("c4", `{"q":"x"}`), answers("c4", 1), session.End{Outcome: session.Stopped})
	if !reflect.DeepEqual(stored, steps) {
		t.Errorf("stored %+v, want %+v", stored, steps)
	}
	if turn.Usage.TotalTokens != 15 || turn.Took <= 0 {
		t.Errorf("turn's usage %+v and time %v, want the reply's", turn.Usage, turn.Took)
	}
	left := open(t, s, in.Session.ID()).Unanswered()
	if len(left) != 2 || turn.Pending[0].Entry != entries["c1"] || left[0].Call != turn.Pending[0].Call || turn.Suspended[0].Entry != entries["c3"] || left[1].Call != turn.Suspended[0].Call ||
		left[0].State != session.Waiting || left[1].State != session.Waiting {
		t.Errorf("reopened, the session holds %+v, want c1 and c3 waiting", left)
	}
}

func TestAResumedTurnIsStoredAheadOfTheInput(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "fetch", `{"target":"a"}`}), textReply(t, "Done."))
	s, w, in := watching(t, user("hi"))
	a := fetching(client, new([]string))
	answered(t, a.Run(t.Context(), in))
	w.batches = nil
	in.Input = []protocol.Item{user("and then?")}
	r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	want := []string{"start resume", "appended 2", "appended 1", "result c1", "turn 0", "appended 1", "model 1", "appended 3", "turn 1", "answer"}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	checkBatches(t, w, []string{"begin", "tool_start"}, []string{"item"}, []string{"item"}, []string{"item", "response", "end"})
	checkAppended(t, s, in, r, 6)
	if msgs := reqs()[1].Messages; msgs[len(msgs)-2].Text != "fetched" || lastText(reqs()[1]) != "and then?" {
		t.Errorf("the resumed request ends with %+v, want the output, then the input", msgs[len(msgs)-2:])
	}
}

func TestNoAppendOfATurnIsCutOff(t *testing.T) {
	input, reply, start, output := []string{"begin", "item"}, []string{"item", "response"}, []string{"tool_start"}, []string{"item"}
	closing := []string{"item", "end"}
	steps := map[string]struct {
		cut     []string
		batches [][]string
		looked  int
		seen    int
		output  string
	}{
		"the reply's":  {cut: reply, batches: [][]string{input, reply, closing}, seen: 2, output: cancelledNever},
		"the start's":  {cut: start, batches: [][]string{input, reply, start, closing}, seen: 4, output: cancelledStart},
		"the output's": {cut: output, batches: [][]string{input, reply, start, output, {"end"}}, seen: 5, looked: 1, output: "found"},
	}
	for name, step := range steps {
		for _, leave := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, leaving the loop %v", name, leave), func(t *testing.T) {
				url, reqs := endpoint(t, toolReply(t, call{"c1", "lookup", `{}`}))
				synctest.Test(t, func(t *testing.T) {
					s, w, in := watching(t, user("hi"))
					in.Input = []protocol.Item{user("input")}
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					release := make(chan struct{})
					var answer context.Context
					before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
						answer = ctx
						return nil, task.Start(ctx, "child", until(release))
					}
					w.during = func(batch []string) error {
						if slices.Equal(batch, step.cut) {
							if leave {
								close(release)
							} else {
								cancel()
							}
							<-answer.Done()
						}
						return nil
					}
					var looked []string
					var r record
					for e, err := range (agent.Agent{
						Hooks:  beforeModel(before),
						Client: dial(t, url, nil), Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked)),
					}).Run(ctx, in) {
						r.add(t, e, err)
						if _, ok := e.(agent.TaskEnd); ok {
							break
						}
					}
					if leave != (r.err == nil) || !leave && !errors.Is(r.err, context.Canceled) {
						t.Errorf("error = %v, want context.Canceled unless the loop was left", r.err)
					}
					checkBatches(t, w, step.batches...)
					if len(r.stored) != step.seen || len(r.turns) != 0 || len(r.results) != 0 || len(reqs()) != 1 || len(looked) != step.looked {
						t.Fatalf("%d entries yielded, %d turns, %d results, %d model calls, %d lookups, want %d, none, none, 1, and %d",
							len(r.stored), len(r.turns), len(r.results), len(reqs()), len(looked), step.seen, step.looked)
					}
					var missed []session.Entry
					for e, err := range s.Read(t.Context(), in.Session.ID(), r.stored[step.seen-1].Position) {
						if err != nil {
							t.Fatal(err)
						}
						missed = append(missed, e)
					}
					if len(missed) == 0 || !reflect.DeepEqual(in.Session.Branch()[1+step.seen:], missed) {
						t.Errorf("after the last entry seen the store holds %+v and the session %+v, want the rest in both", missed, in.Session.Branch()[1+step.seen:])
					}
					checkOneAnswer(t, s, in, 1, session.Cancelled)
					checkOutputs(t, s, in, "c1 "+step.output)
				})
			})
		}
	}
}

func checkOutputs(t *testing.T, s session.Sessions, in agent.Answer, want ...string) {
	t.Helper()
	var got []string
	for _, item := range open(t, s, in.Session.ID()).Items() {
		if out, ok := item.(protocol.FunctionCallOutput); ok {
			got = append(got, out.CallID+" "+text(out))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the session holds the outputs %q, want %q", got, want)
	}
}

func TestACancelKeepsTheStepsAlreadyStored(t *testing.T) {
	input, reply, start, output, end := []string{"begin", "item"}, []string{"item", "item", "response"}, []string{"tool_start"}, []string{"item"}, []string{"end"}
	closesOne, closesTwo := []string{"item", "end"}, []string{"item", "item", "end"}
	cases := map[string]struct {
		event   string
		policy  string
		effect  policy.Effect
		run     bool
		failure error
		batches [][]string
		outputs []string
		waits   int
	}{
		"as the model streams":           {event: "model 1", batches: [][]string{input, end}},
		"at the reply's last event":      {event: "completed", batches: [][]string{input, end}},
		"at the reply's Appended":        {event: "appended 3", batches: [][]string{input, reply, closesTwo}, outputs: []string{"c1 " + cancelledNever, "c2 " + cancelledNever}},
		"at a ToolCall":                  {event: "call c1", batches: [][]string{input, reply, closesTwo}, outputs: []string{"c1 " + cancelledNever, "c2 " + cancelledNever}},
		"as a call is allowed":           {policy: "c1", effect: policy.Allow, batches: [][]string{input, reply, closesTwo}, outputs: []string{"c1 " + cancelledNever, "c2 " + cancelledNever}},
		"as a call is asked":             {policy: "c1", effect: policy.Ask, batches: [][]string{input, reply, closesTwo}, outputs: []string{"c1 " + cancelledNever, "c2 " + cancelledNever}},
		"at the start's Appended":        {event: "appended 1", batches: [][]string{input, reply, start, closesTwo}, outputs: []string{"c1 " + cancelledStart, "c2 " + cancelledNever}},
		"as a tool runs":                 {run: true, batches: [][]string{input, reply, start, output, closesOne}, outputs: []string{"c1 found", "c2 " + cancelledNever}},
		"as a tool fails":                {run: true, failure: errors.New("cut"), batches: [][]string{input, reply, start, closesTwo}, outputs: []string{"c1 " + cancelledStart, "c2 " + cancelledNever}},
		"as a tool suspends its call":    {run: true, failure: tool.ErrSuspend, batches: [][]string{input, reply, start, {"stop"}, closesOne}, outputs: []string{"c2 " + cancelledNever}, waits: 1},
		"at a ToolResult, between calls": {event: "result c1", batches: [][]string{input, reply, start, output, closesOne}, outputs: []string{"c1 found", "c2 " + cancelledNever}},
		"as the second is allowed":       {policy: "c2", effect: policy.Allow, batches: [][]string{input, reply, start, output, closesOne}, outputs: []string{"c1 found", "c2 " + cancelledNever}},
		"at the last call's ToolResult":  {event: "result c2", batches: [][]string{input, reply, start, output, start, output, end}, outputs: []string{"c1 found", "c2 found"}},
		"at the TurnEnd":                 {event: "turn 1", batches: [][]string{input, reply, start, output, start, output, end}, outputs: []string{"c1 found", "c2 found"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"c1"}`}, call{"c2", "lookup", `{"q":"c2"}`}), textReply(t, "never"))
			s, w, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			look := lookup(new([]string))
			look.Key = "q"
			look.Run = func(context.Context, tool.Call) (tool.Result, error) {
				if c.run {
					cancel()
				}
				return tool.Text("found"), c.failure
			}
			r := collect(t, handling(agent.Agent{
				Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look),
				Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
					if id, _ := pc.Value("q"); id == c.policy {
						cancel()
						return c.effect, nil
					}
					return policy.Allow, nil
				}),
			}.Run(ctx, in), func(e agent.Event) {
				at := kind(e)
				if m, ok := e.(agent.ModelEvent); ok {
					if _, ok := m.Event.(protocol.ResponseCompleted); ok {
						at = "completed"
					}
				}
				if at == c.event {
					cancel()
				}
			}))
			if !errors.Is(r.err, context.Canceled) || len(reqs()) != 1 {
				t.Errorf("error %v after %d model calls, want context.Canceled after one", r.err, len(reqs()))
			}
			checkBatches(t, w, c.batches...)
			checkOutputs(t, s, in, c.outputs...)
			checkOneAnswer(t, s, in, 1, session.Cancelled)
			if left := open(t, s, in.Session.ID()); len(left.Waiting().Suspended) != c.waits || len(left.Unanswered()) != c.waits {
				t.Errorf("the session is left with %+v, want %d suspended alone", left.Unanswered(), c.waits)
			}
		})
	}
}

func TestASessionChangedAtAnyStepStoresNothingMore(t *testing.T) {
	changes := map[string]func(t *testing.T, s session.Sessions, held *session.Session){
		"an append to the same value": func(t *testing.T, _ session.Sessions, held *session.Session) { add(t, held, data(user("theirs"))...) },
		"a move of the same value": func(t *testing.T, _ session.Sessions, held *session.Session) {
			if err := held.Move(t.Context(), ""); err != nil {
				t.Error(err)
			}
		},
		"an append through another": func(t *testing.T, s session.Sessions, held *session.Session) {
			add(t, open(t, s, held.ID()), data(user("theirs"))...)
		},
	}
	whens := map[string]struct {
		event                 string
		input                 bool
		models, looked, turns int
	}{
		"in a hook once the input is stored": {event: "before", input: true},
		"before a call with no input":        {event: "before"},
		"in the Begin's Appended":            {event: "appended 1", models: 1},
		"as the model streams":               {event: "model 1", models: 1},
		"in the reply's Appended":            {event: "appended 2", models: 1},
		"in its ToolCall":                    {event: "call c1", models: 1},
		"as a call is checked":               {event: "policy", models: 1},
		"in the start's Appended":            {event: "appended 1", input: true, models: 1, looked: 1},
		"as a tool runs":                     {event: "run", models: 1, looked: 1},
		"in its ToolResult":                  {event: "result c1", models: 1, looked: 1, turns: 1},
		"in the TurnEnd":                     {event: "turn 1", models: 1, looked: 1, turns: 1},
	}
	for name, change := range changes {
		for when, c := range whens {
			t.Run(name+" "+when, func(t *testing.T) {
				client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "never"))
				s, w, in := watching(t, user("hi"))
				if c.input {
					in.Input = []protocol.Item{user("input")}
				}
				w.during = func(batch []string) error {
					if endsIn(batch) {
						t.Error("the answer tried to store its End after the conflict")
					}
					return nil
				}
				changed := 0
				at := func(event string) {
					if event == c.event && changed == 0 {
						change(t, s, in.Session)
						changed = len(w.batches)
					}
				}
				before := func(context.Context, int) ([]protocol.Item, error) {
					at("before")
					return nil, nil
				}
				looked := 0
				look := lookup(nil)
				look.Run = func(context.Context, tool.Call) (tool.Result, error) {
					looked++
					at("run")
					return tool.Text("found"), nil
				}
				r := collect(t, handling(agent.Agent{
					Hooks:  beforeModel(before),
					Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look),
					Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
						at("policy")
						return policy.Allow, nil
					}),
				}.Run(t.Context(), in), func(e agent.Event) { at(kind(e)) }))
				if !errors.Is(r.err, store.ErrConflict) {
					t.Errorf("error = %v, want one matching ErrConflict", r.err)
				}
				if changed == 0 || len(w.batches) != changed {
					t.Errorf("appends = %q, want none after the change, number %d", w.batches, changed)
				}
				if len(reqs()) != c.models || looked != c.looked || len(r.turns) != c.turns {
					t.Errorf("model calls %d, lookups %d, turns %d, want %d, %d, and %d", len(reqs()), looked, len(r.turns), c.models, c.looked, c.turns)
				}
			})
		}
	}
}

func TestAnAnswerInsideAToolSettlesItsCallAndEndsTheOuterOne(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "nest", `{}`}), textReply(t, "Second's."), textReply(t, "never"))
	s, w, in := watching(t)
	second := agent.Agent{Client: client, Model: "agent", MaxCalls: 1}
	nest := tool.Tool{Name: "nest", Facts: tool.Facts{ReadOnly: true}, Run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
		answered(t, second.Run(ctx, agent.Answer{Session: in.Session, Input: []protocol.Item{user("second")}}))
		return tool.Text("nested"), nil
	}}
	in.Input = []protocol.Item{user("first")}
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(nest)}.Run(t.Context(), in))
	if !errors.Is(r.err, store.ErrConflict) || len(r.turns) != 0 || len(reqs()) != 2 {
		t.Errorf("error %v after %d turns and %d model calls, want ErrConflict after no turn of its own and 2", r.err, len(r.turns), len(reqs()))
	}
	checkBatches(t, w,
		[]string{"begin", "item"}, []string{"item", "response"}, []string{"tool_start"},
		[]string{"begin", "item"}, []string{"item"}, []string{"item", "response", "end"},
	)
	checkHolds(t, s, in.Session.ID(), "first", "?", "?", "second", "Second's.")
	checkOutputs(t, s, in, "c1 "+interrupted)
}

func TestAStaleResumeRunsNothing(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "fetch", `{"target":"a"}`}), textReply(t, "Done."), textReply(t, "never"))
	s, w, in := watching(t, user("hi"))
	var fetched []string
	a := fetching(client, &fetched)
	answered(t, a.Run(t.Context(), in))
	approve := approving(t, in.Session, "c1")
	stale := agent.Answer{Session: open(t, s, in.Session.ID()), Input: []protocol.Item{user("input")}}
	answered(t, a.Resume(t.Context(), in, approve))
	w.batches = nil
	a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
		t.Error("the policy was asked, want the stale session refused first")
		return policy.Allow, nil
	})
	r := collect(t, a.Resume(t.Context(), stale, approve))
	if !errors.Is(r.err, store.ErrConflict) || len(r.events) != 2 || !slices.Equal(kinds(r), []string{"start resume", "answer failed"}) {
		t.Errorf("error %v after events %q, want ErrConflict after the start and the answer's end alone", r.err, kinds(r))
	}
	if len(fetched) != 1 || len(reqs()) != 2 {
		t.Errorf("fetches %d, model calls %d, want only the first resume's, 1 and 2", len(fetched), len(reqs()))
	}
	checkBatches(t, w)
}

func TestADecisionReachesTheWaitingOneOfTwoCallsThatShareAnID(t *testing.T) {
	const asked, open = `{"q":"asked"}`, `{"q":"open"}`
	for name, args := range map[string][2]string{"the first waits": {asked, open}, "the second waits": {open, asked}} {
		for _, suspends := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, suspended %v", name, suspends), func(t *testing.T) {
				client, _ := serve(t, toolReply(t, call{"c1", "look", args[0]}, call{"c1", "look", args[1]}), textReply(t, "Done."))
				var ran []string
				suspend := suspends
				look := tool.Tool{Name: "look", Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
					ran = append(ran, string(c.Arguments))
					if suspend && string(c.Arguments) == asked {
						return tool.Result{}, tool.ErrSuspend
					}
					return tool.Text("looked"), nil
				}}
				rules := policy.Rules{{Tool: "look", Effect: policy.Allow}}
				if !suspends {
					rules = append(rules, policy.Rule{Tool: "look", Argument: "q", Values: []string{"asked"}, Effect: policy.Ask})
				}
				s, _, in := watching(t, user("hi"))
				a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look), Policy: rules}
				answered(t, a.Run(t.Context(), in))
				suspend, ran = false, nil
				reopened := openAnswer(t, s, in)
				r := answered(t, a.Resume(t.Context(), reopened, approveAll(reopened.Session)))
				if !slices.Equal(ran, []string{asked}) || r.result.Response.OutputText() != "Done." {
					t.Errorf("the resume ran %q and answered %+v, want the waiting call alone, then Done.", ran, r.result)
				}
				if left := reopened.Session.Unanswered(); len(left) != 0 {
					t.Errorf("the session still holds %+v, want none", left)
				}
			})
		}
	}
}

func openAnswer(t *testing.T, s session.Sessions, in agent.Answer) agent.Answer {
	t.Helper()
	in.Session = open(t, s, in.Session.ID())
	return in
}

func TestAStrandedCallEndsTheAnswer(t *testing.T) {
	stranded := protocol.FunctionCall{CallID: "c8", Name: "lookup", Arguments: `{}`}
	waits := protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`}
	starts := 0
	methods := map[string]func(agent.Agent, agent.Answer) iter.Seq2[agent.Event, error]{
		"Run": func(a agent.Agent, in agent.Answer) iter.Seq2[agent.Event, error] { return a.Run(t.Context(), in) },
		"Resume": func(a agent.Agent, in agent.Answer) iter.Seq2[agent.Event, error] {
			return a.Resume(t.Context(), in, approveAll(in.Session))
		},
		"Await": func(a agent.Agent, in agent.Answer) iter.Seq2[agent.Event, error] {
			return a.Await(t.Context(), in, func(context.Context) error {
				starts++
				return nil
			})
		},
	}
	for method, start := range methods {
		for _, beside := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, beside a waiting call %v", method, beside), func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "never"))
				_, w, in := watching(t, user("hi"), stranded)
				if beside {
					add(t, in.Session, session.Item{Item: waits}, suspending(waits))
					w.batches = nil
				}
				in.Input = []protocol.Item{user("input")}
				var looked []string
				r := collect(t, start(agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked))}, in))
				pending := beside && method != "Resume"
				if errors.Is(r.err, agent.ErrPending) != pending || errors.Is(r.err, agent.ErrNothingPending) {
					t.Errorf("error %v, want ErrPending %v", r.err, pending)
				}
				if r.err == nil || !pending && !strings.Contains(r.err.Error(), `"c8" of tool lookup`) {
					t.Errorf("error = %v, want it to name the stranded call", r.err)
				}
				if len(r.events) != 0 || len(looked) != 0 || len(reqs()) != 0 || starts != 0 {
					t.Errorf("events %q, lookups %d, model calls %d, starts %d, want none", kinds(r), len(looked), len(reqs()), starts)
				}
				checkBatches(t, w)
			})
		}
	}
}

func TestAFailedAppendEndsTheAnswerAndRunsNothingMore(t *testing.T) {
	input, reply, start, output, end := []string{"begin", "item"}, []string{"item", "item", "response"}, []string{"tool_start"}, []string{"item"}, []string{"end"}
	closing := []string{"item", "item", "end"}
	for name, c := range map[string]struct {
		fails   []string
		models  int
		looked  int
		batches [][]string
		outputs []string
	}{
		"of the input": {fails: input},
		"of the reply": {fails: reply, models: 1, batches: [][]string{input, end}},
		"of a start":   {fails: start, models: 1, batches: [][]string{input, reply, closing}, outputs: []string{"c1 " + failedNever, "c2 " + failedNever}},
		"of an output": {fails: output, models: 1, looked: 1, batches: [][]string{input, reply, start, closing}, outputs: []string{"c1 " + failedStart, "c2 " + failedNever}},
	} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}, call{"c2", "lookup", `{}`}), textReply(t, "never"))
			s, w, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			failures := 0
			w.during = func(batch []string) error {
				if slices.Equal(batch, c.fails) {
					failures++
					return errFull
				}
				return nil
			}
			var looked []string
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked))}.Run(t.Context(), in))
			if !errors.Is(r.err, errFull) || errors.Is(r.err, store.ErrConflict) || failures != 1 {
				t.Errorf("error %v after %d failed appends, want the store's after one", r.err, failures)
			}
			if len(looked) != c.looked || len(reqs()) != c.models || len(r.turns) != 0 || len(r.results) != 0 {
				t.Errorf("tool runs %d, model calls %d, turns %d, results %d, want %d, %d, and none", len(looked), len(reqs()), len(r.turns), len(r.results), c.looked, c.models)
			}
			checkBatches(t, w, c.batches...)
			checkOutputs(t, s, in, c.outputs...)
			if in.Session.Unfinished() {
				t.Error("the session is unfinished, want its End stored after the failure")
			}
		})
	}
}

func TestTheScratchIsTheSessionsAndClosesAfterTheTasks(t *testing.T) {
	boom := errors.New("boom")
	at := map[string]func(cancel func()) (bool, error){
		"the answer ends": func(func()) (bool, error) { return false, nil },
		"a hook fails":    func(func()) (bool, error) { return false, boom },
		"a panic":         func(func()) (bool, error) { panic(boom) },
		"a break":         func(func()) (bool, error) { return true, nil },
		"a cancel": func(cancel func()) (bool, error) {
			cancel()
			return false, nil
		},
	}
	fails := map[string]error{"a hook fails": boom, "a cancel": context.Canceled}
	for name, end := range at {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "write", `{}`}, call{"c2", "write", `{}`}), textReply(t, "Done."))
			in := hi(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var roots []*os.Root
			var late error
			tasked := false
			release := make(chan struct{})
			write := tool.Tool{Name: "write", Facts: tool.Facts{Confined: true}, Run: func(ctx context.Context, c tool.Call) (tool.Result, error) {
				roots = append(roots, c.Scratch)
				if err := c.Scratch.WriteFile(c.ID, []byte("written"), 0o600); err != nil {
					return tool.Result{}, err
				}
				if c.ID == "c2" {
					return tool.Text("written"), nil
				}
				return tool.Text("written"), task.Start(ctx, "child", func(ctx context.Context) []protocol.Item {
					select {
					case <-ctx.Done():
					case <-release:
					}
					late = c.Scratch.WriteFile("late", nil, 0o600)
					tasked = true
					return nil
				})
			}}
			leave := false
			var failed error
			before := func(_ context.Context, call int) ([]protocol.Item, error) {
				if call == 1 {
					return nil, nil
				}
				var err error
				leave, err = end(cancel)
				return nil, err
			}
			func() {
				defer func() {
					if got := recover(); got != nil && got != any(boom) {
						panic(got)
					}
				}()
				for e, err := range (agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 3, Trusted: sources(write)}).Run(ctx, in) {
					failed = err
					if _, ok := e.(agent.ModelEvent); ok && leave {
						break
					}
					if turn, ok := e.(agent.TurnEnd); ok && turn.Turn.Call == 2 {
						close(release)
					}
				}
			}()
			if want := fails[name]; !errors.Is(failed, want) {
				t.Errorf("the loop's last error = %v, want %v", failed, want)
			}
			if len(roots) != 2 || roots[0] != roots[1] {
				t.Fatalf("the calls carried %v, want one directory", roots)
			}
			if !tasked || late != nil {
				t.Errorf("the task ended %v and wrote with %v, want the scratch open until it has", tasked, late)
			}
			if _, err := roots[0].Stat("."); !errors.Is(err, fs.ErrClosed) {
				t.Errorf("after the answer the scratch = %v, want it closed", err)
			}
			again, err := in.Session.Scratch()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = again.Close() }()
			for _, file := range []string{"c1", "c2", "late"} {
				if _, err := again.Stat(file); err != nil {
					t.Errorf("the session's scratch holds no %s: %v", file, err)
				}
			}
		})
	}
}

func TestAScratchThatCannotBeOpenedEndsTheAnswerFirst(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	s := inMemory(t)
	s.ScratchDir = filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(s.ScratchDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := agent.Answer{Session: create(t, s, user("hi")), Input: []protocol.Item{user("input")}}
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
	if r.err == nil || !strings.Contains(r.err.Error(), "scratch") || len(r.events) != 0 || len(reqs()) != 0 {
		t.Errorf("error %v after events %q and %d model calls, want the scratch's alone", r.err, kinds(r), len(reqs()))
	}
	checkHolds(t, s, in.Session.ID(), "hi")
}

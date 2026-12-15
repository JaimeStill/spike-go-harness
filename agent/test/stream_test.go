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

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func kind(e agent.Event) string {
	switch e := e.(type) {
	case agent.AnswerStart:
		k := "start " + map[agent.Method]string{agent.MethodRun: "run", agent.MethodAwait: "await", agent.MethodResume: "resume"}[e.Method]
		if e.Unfinished {
			k += " unfinished"
		}
		return k
	case agent.ModelEvent:
		return fmt.Sprintf("model %d", e.Call)
	case agent.Repeat:
		return fmt.Sprintf("repeat %d", e.Call)
	case agent.ToolCall:
		return "call " + e.Call.CallID
	case agent.ArtifactSaved:
		return fmt.Sprintf("saved %s %d", e.Artifact.Name, e.Artifact.Version)
	case agent.ToolResult:
		return "result " + e.Output.CallID
	case agent.Appended:
		return fmt.Sprintf("appended %d", len(e.Entries))
	case agent.Compacted:
		return fmt.Sprintf("compacted %s %d %d", e.Layer, e.Before, e.After)
	case agent.SummaryFailed:
		return fmt.Sprintf("summary failed %d", e.Call)
	case agent.TurnEnd:
		return fmt.Sprintf("turn %d", e.Turn.Call)
	case agent.Waiting:
		return fmt.Sprintf("waiting %d", e.Running)
	case agent.TaskEnd:
		return "end " + e.ID
	case agent.AnswerEnd:
		if e.Outcome == session.Failed || e.Outcome == session.Cancelled {
			return "answer " + string(e.Outcome)
		}
		return "answer"
	}
	return fmt.Sprintf("%T", e)
}

func kinds(r record) []string {
	var all []string
	for _, e := range r.events {
		all = append(all, kind(e))
	}
	return slices.Compact(all)
}

func TestRunYieldsEventsInOrder(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}, call{"c2", "lookup", `{}`}), textReply(t, "done"))
	var looked []string
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked))}.Run(t.Context(), hi(t)))
	want := []string{"start run", "appended 1", "model 1", "appended 3", "call c1", "appended 1", "result c1", "call c2", "appended 1", "result c2", "turn 1", "model 2", "appended 3", "turn 2", "answer"}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestRunGoesOnOnlyOnceTheBodyHasHandledTheEvent(t *testing.T) {
	url, reqs := endpoint(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "done"))
	synctest.Test(t, func(t *testing.T) {
		var looked []string
		before := 0
		in := hi(t)
		hooks := beforeModel(func(_ context.Context, call int) ([]protocol.Item, error) {
			before = call
			return nil, nil
		})
		turns := 0
		for e, err := range (agent.Agent{
			Hooks:  hooks,
			Client: dial(t, url, nil), Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked)),
		}).Run(t.Context(), in) {
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			switch e := e.(type) {
			case agent.ToolCall:
				if len(looked) != 0 {
					t.Error("the tool ran while the body handled its ToolCall")
				}
			case agent.TurnEnd:
				turns++
				if n := len(reqs()); n != e.Turn.Call || before != e.Turn.Call {
					t.Errorf("%d model requests and the hook at call %d while the body handled turn %d, want neither beyond it", n, before, e.Turn.Call)
				}
			}
		}
		if turns != 2 || len(looked) != 1 || len(reqs()) != 2 {
			t.Errorf("turns %d, tool runs %d, model calls %d, want 2, 1, and 2", turns, len(looked), len(reqs()))
		}
	})
}

func fromTheModel(seq events) events {
	return func(yield func(agent.Event, error) bool) {
		for e, err := range seq {
			switch e.(type) {
			case agent.AnswerStart, agent.Appended:
				continue
			}
			if !yield(e, err) {
				return
			}
		}
	}
}

func TestRunLeavingTheLoopCancelsTheAnswerAndWaitsForIt(t *testing.T) {
	type seq = iter.Seq2[agent.Event, error]
	unbroken := "the loop went on"
	ways := map[string]func(seq) any{
		"break": func(s seq) any {
			var failed error
			for _, err := range s {
				failed = err
				if err == nil {
					break
				}
			}
			return failed
		},
		"return": func(s seq) any {
			for _, err := range s {
				return err
			}
			return unbroken
		},
		"panic": func(s seq) (raised any) {
			defer func() { raised = recover() }()
			for _, err := range s {
				panic(fmt.Sprintf("the body's, error %v", err))
			}
			return unbroken
		},
		"goexit": func(s seq) any {
			for _, err := range s {
				if err == nil {
					runtime.Goexit()
				}
			}
			return unbroken
		},
	}
	wants := map[string]any{"break": error(nil), "return": error(nil), "panic": "the body's, error <nil>"}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			url, reqs := endpoint(t, textReply(t, "never"))
			synctest.Test(t, func(t *testing.T) {
				closed := false
				client := dial(t, url, func() {
					synctest.Wait()
					closed = true
				})
				var answer context.Context
				in := hi(t)
				before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
					answer = ctx
					return nil, nil
				}
				s := fromTheModel(agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 2}.Run(t.Context(), in))
				left := make(chan struct{})
				var got any
				go func() {
					defer close(left)
					defer func() {
						if !closed {
							t.Error("control left the loop before the answer's model call had ended")
						}
						if !errors.Is(answer.Err(), context.Canceled) {
							t.Errorf("the answer's ctx = %v, want it cancelled", answer.Err())
						}
					}()
					got = way(s)
				}()
				<-left
				if got != wants[name] {
					t.Errorf("leaving the loop gave %v, want %v", got, wants[name])
				}
				if len(reqs()) != 1 {
					t.Errorf("model calls = %d, want 1", len(reqs()))
				}
			})
		})
	}
}

func TestRunCancelledReturnsOnceTheToolHas(t *testing.T) {
	url, _ := endpoint(t, toolReply(t, call{"c1", "slow", `{}`}))
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := make(chan struct{})
		finished := false
		slow := tool.Tool{Name: "slow", Facts: tool.Facts{ReadOnly: true}, Run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
			close(started)
			<-ctx.Done()
			synctest.Wait()
			finished = true
			return tool.Text("late"), nil
		}}
		go func() {
			<-started
			cancel()
		}()
		r := collect(t, agent.Agent{Client: dial(t, url, nil), Model: "agent", MaxCalls: 2, Trusted: sources(slow)}.Run(ctx, hi(t)))
		if !finished {
			t.Error("the loop ended before the tool returned")
		}
		if !errors.Is(r.err, context.Canceled) || len(r.results) != 0 {
			t.Errorf("error %v and %d results, want context.Canceled and no result", r.err, len(r.results))
		}
	})
}

func TestRunCancelInTheBodyEndsTheEvents(t *testing.T) {
	cases := map[string]struct {
		at           string
		skip         int
		looked, reqs int
	}{
		"the Begin's Appended":        {"appended 1", 0, 0, 0},
		"the stream":                  {"model 1", 0, 0, 1},
		"the reply's Appended":        {"appended 2", 0, 0, 1},
		"its ToolCall":                {"call c1", 0, 0, 1},
		"the start's Appended":        {"appended 1", 1, 0, 1},
		"the output's Appended":       {"appended 1", 2, 1, 1},
		"its ToolResult":              {"result c1", 0, 1, 1},
		"its TurnEnd":                 {"turn 1", 0, 1, 1},
		"the last reply's Appended":   {"appended 3", 0, 1, 2},
		"the TurnEnd of the last one": {"turn 2", 0, 1, 2},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "done"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var looked []string
			befores := 0
			in := hi(t)
			before := func(context.Context, int) ([]protocol.Item, error) {
				befores++
				return nil, nil
			}
			var r record
			seen := 0
			for e, err := range (agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked))}).Run(ctx, in) {
				if ctx.Err() != nil && e != nil && kind(e) != "answer cancelled" {
					t.Errorf("event %s follows the cancel", kind(e))
				}
				r.add(t, e, err)
				if e != nil && kind(e) == want.at {
					if seen++; seen > want.skip {
						cancel()
					}
				}
			}
			if !errors.Is(r.err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", r.err)
			}
			if len(looked) != want.looked || len(reqs()) != want.reqs || befores != max(want.reqs, 1) {
				t.Errorf("tool runs %d, model calls %d, hook calls %d, want %d, %d, and %d",
					len(looked), len(reqs()), befores, want.looked, want.reqs, max(want.reqs, 1))
			}
		})
	}
}

func TestRunCancelAtAnswerEndAddsNothing(t *testing.T) {
	client, _ := serve(t, textReply(t, "done"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := answered(t, func(yield func(agent.Event, error) bool) {
		for e, err := range (agent.Agent{Client: client, Model: "agent", MaxCalls: 1}).Run(ctx, hi(t)) {
			if _, ok := e.(agent.AnswerEnd); ok {
				cancel()
			}
			if !yield(e, err) {
				return
			}
		}
	})
	if ctx.Err() == nil || r.result.Response.OutputText() != "done" {
		t.Errorf("ctx %v, answer %+v, want the answer, its ctx cancelled", ctx.Err(), r.result)
	}
}

func TestRunErrorOfADoneContext(t *testing.T) {
	t.Run("done before the answer", func(t *testing.T) {
		client, reqs := serve(t, textReply(t, "never"))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		reads := 0
		r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: []tool.Source{
			source(func(context.Context) ([]tool.Tool, error) {
				reads++
				return nil, nil
			}),
		}}.Run(ctx, hi(t)))
		if !errors.Is(r.err, context.Canceled) || len(r.events) != 0 || reads != 0 || len(reqs()) != 0 {
			t.Errorf("error %v, %d events, %d source reads, %d model calls, want context.Canceled alone", r.err, len(r.events), reads, len(reqs()))
		}
	})
	t.Run("done as a source is read", func(t *testing.T) {
		client, reqs := serve(t, textReply(t, "never"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		befores := 0
		in := hi(t)
		before := func(context.Context, int) ([]protocol.Item, error) {
			befores++
			return nil, nil
		}
		r := collect(t, agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1, Trusted: []tool.Source{
			source(func(context.Context) ([]tool.Tool, error) {
				cancel()
				return nil, nil
			}),
		}}.Run(ctx, in))
		if !errors.Is(r.err, context.Canceled) || !slices.Equal(kinds(r), []string{"start run", "answer cancelled"}) || len(r.events) != 2 || befores != 0 || len(reqs()) != 0 {
			t.Errorf("error %v, events %q, %d hook calls, %d model calls, want context.Canceled after the start and the answer's end alone", r.err, kinds(r), befores, len(reqs()))
		}
	})
	t.Run("done beside another failure", func(t *testing.T) {
		client, _ := serve(t, textReply(t, "never"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		boom := errors.New("queue unavailable")
		in := hi(t)
		before := func(context.Context, int) ([]protocol.Item, error) {
			cancel()
			return nil, boom
		}
		r := collect(t, agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 1}.Run(ctx, in))
		if !errors.Is(r.err, context.Canceled) || !errors.Is(r.err, boom) {
			t.Errorf("error = %v, want both context.Canceled and %v", r.err, boom)
		}
	})
}

func calling(t *testing.T, f func()) map[string]iter.Seq2[agent.Event, error] {
	t.Helper()
	seq := func(adjust func(*agent.Agent, *agent.Answer)) iter.Seq2[agent.Event, error] {
		client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}))
		a, in := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(new([]string)))}, hi(t)
		adjust(&a, &in)
		return a.Run(t.Context(), in)
	}
	return map[string]iter.Seq2[agent.Event, error]{
		"tool": seq(func(a *agent.Agent, _ *agent.Answer) {
			a.Trusted = sources(tool.Tool{Name: "lookup", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
				f()
				return tool.Result{}, nil
			}})
		}),
		"source": seq(func(a *agent.Agent, _ *agent.Answer) {
			a.Trusted = []tool.Source{source(func(context.Context) ([]tool.Tool, error) {
				f()
				return nil, nil
			})}
		}),
		"policy": seq(func(a *agent.Agent, _ *agent.Answer) {
			a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
				f()
				return policy.Allow, nil
			})
		}),
		"a hook": seq(func(a *agent.Agent, _ *agent.Answer) {
			a.Hooks = beforeModel(func(context.Context, int) ([]protocol.Item, error) {
				f()
				return nil, nil
			})
		}),
	}
}

func TestRunRaisesAPanicOnTheRangingGoroutine(t *testing.T) {
	boom := errors.New("nil index")
	for name, seq := range calling(t, func() { panic(boom) }) {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := recover(); got != any(boom) {
					t.Errorf("recovered %v, want the original value %v", got, boom)
				}
			}()
			for e, err := range seq {
				if err != nil {
					t.Errorf("the answer ended with error %v, want its panic", err)
				}
				if _, ok := e.(agent.TurnEnd); ok {
					t.Error("a turn ended, want its panic first")
				}
			}
		})
	}
}

func TestRunEndsWithAnErrorOnGoexit(t *testing.T) {
	for name, seq := range calling(t, runtime.Goexit) {
		t.Run(name, func(t *testing.T) {
			r := collect(t, seq)
			if r.err == nil || len(r.turns) != 0 {
				t.Errorf("error %v and %d turns, want an error and no turn", r.err, len(r.turns))
			}
		})
	}
}

func checkSpent(t *testing.T, seq iter.Seq2[agent.Event, error], s *session.Session) {
	t.Helper()
	before := s.Position()
	r := collect(t, seq)
	if r.err == nil || !strings.Contains(r.err.Error(), "single-use") || len(r.events) != 0 {
		t.Errorf("a second range gave error %v after events %q, want an error alone that says single-use", r.err, kinds(r))
	}
	if s.Position() != before {
		t.Errorf("a second range moved the session from %d to %d", before, s.Position())
	}
	if _, err := s.Append(t.Context()); err != nil {
		t.Errorf("after a second range the session = %v, want it current", err)
	}
}

func TestRunIsSingleUse(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "once"), textReply(t, "never"))
	var looked []string
	trusted := sources(lookup(&looked))
	in := hi(t)
	in.Input = []protocol.Item{user("and this")}
	seq := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: trusted}.Run(t.Context(), in)
	clear(trusted)
	if got := answered(t, seq).result.Response.OutputText(); got != "once" {
		t.Errorf("answer = %q, want once", got)
	}
	checkSpent(t, seq, in.Session)
	if len(looked) != 1 || len(reqs()) != 2 {
		t.Errorf("tool runs %d, model calls %d, want 1 and 2", len(looked), len(reqs()))
	}
}

func TestASequenceLeftEarlyIsSpent(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	in := hi(t)
	in.Input = []protocol.Item{user("and this")}
	seq := agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in)
	for e, err := range seq {
		if err != nil || kind(e) != "start run" {
			t.Errorf("the first pair = (%v, %v), want the answer's start", e, err)
		}
		break
	}
	checkSpent(t, seq, in.Session)
	if len(reqs()) != 0 {
		t.Errorf("model calls = %d, want none", len(reqs()))
	}
}

func scribbleItems(items []protocol.Item) {
	for i, item := range items {
		switch item := item.(type) {
		case protocol.Message:
			scribbleParts(item.Content)
		case protocol.FunctionCallOutput:
			scribbleParts(item.OutputParts)
		case protocol.Reasoning:
			clear(item.Content)
		}
		items[i] = user("scribble")
	}
}

func scribbleParts(parts []protocol.ContentPart) {
	for i, p := range parts {
		if audio, ok := p.(protocol.InputAudio); ok {
			clear(audio.Data)
		}
		parts[i] = protocol.InputText{Text: "scribble"}
	}
}

func scribblePending(pending []session.Pending) {
	for i := range pending {
		clear(pending[i].Arguments)
		if always := pending[i].Always; always != nil {
			clear(always.Values)
			*always = policy.Rule{}
		}
		pending[i] = session.Pending{}
	}
}

func scribble(e agent.Event) {
	switch e := e.(type) {
	case agent.ModelEvent:
		switch m := e.Event.(type) {
		case protocol.ResponseCreated:
			*m.Response = protocol.Response{}
		case protocol.OutputItemDone:
			scribbleItems([]protocol.Item{m.Item})
		case protocol.ResponseCompleted:
			scribbleItems(m.Response.Output)
			*m.Response = protocol.Response{}
		}
	case agent.ToolResult:
		scribbleParts(e.Output.OutputParts)
	case agent.TaskEnd:
		scribbleItems(e.Items)
	case agent.Appended:
		for i := range e.Entries {
			switch data := e.Entries[i].Data.(type) {
			case session.Item:
				scribbleItems([]protocol.Item{data.Item})
			case session.Stop:
				scribblePending(data.Pending)
				clear(data.Suspended)
			case session.ToolStart:
				clear(data.Arguments)
			}
			e.Entries[i] = session.Entry{}
		}
	case agent.TurnEnd:
		scribbleItems(e.Turn.Input)
		scribbleItems(e.Turn.Output)
		for i := range e.Turn.ToolOutputs {
			scribbleParts(e.Turn.ToolOutputs[i].OutputParts)
			e.Turn.ToolOutputs[i] = protocol.FunctionCallOutput{}
		}
		scribblePending(e.Turn.Pending)
		clear(e.Turn.Suspended)
	}
}

func TestRunSharesNothingWithTheHost(t *testing.T) {
	answer := func(t *testing.T, spoil bool) ([]string, agent.Result, []session.Data) {
		t.Helper()
		last := reply(t, "tool_calls", "Fetching.", call{"c2", "fetch", `{"q":"b"}`}, call{"c3", "wait", `{}`})
		last.Frames = slices.Insert(last.Frames, 1, chunk(t, map[string]any{"reasoning_content": "Fetch, then wait."}, nil, nil))
		client, reqs := serve(t, reply(t, "tool_calls", "Looking.", call{"c1", "lookup", `{"q":"a"}`}), last)
		audio := protocol.InputAudio{Data: []byte("RIFF"), Format: protocol.AudioFormatWAV}
		in := hi(t)
		in.Input = []protocol.Item{
			protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{audio}},
			protocol.FunctionCall{CallID: "c0", Name: "lookup", Arguments: `{}`},
			protocol.FunctionCallOutput{CallID: "c0", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "found"}}},
		}
		queued := []protocol.Item{user("queued")}
		handed := false
		before := func(_ context.Context, call int) ([]protocol.Item, error) {
			if call == 1 {
				handed = true
				return queued, nil
			}
			return nil, nil
		}
		found := tool.Text("found")
		keyed := fetch(new([]string), tool.Facts{})
		keyed.Key = "q"
		suspend := true
		seq := agent.Agent{
			Hooks:  beforeModel(before),
			Client: client, Model: "agent", MaxCalls: 4, Audio: true,
			Trusted: sources(
				tool.Tool{Name: "lookup", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
					return found, nil
				}},
				keyed,
				waiting(new([]string), &suspend),
			),
			Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
				if spoil {
					clear(c.Arguments)
				}
				return policy.Default(c), nil
			}),
		}.Run(t.Context(), in)
		if spoil {
			scribbleItems(in.Input)
		}
		var result agent.Result
		for e, err := range seq {
			if err != nil {
				t.Fatal(err)
			}
			if end, ok := e.(agent.AnswerEnd); ok {
				result = end.Result
			}
			if spoil {
				scribble(e)
				if handed {
					scribbleItems(queued)
				}
				if _, ok := e.(agent.ToolResult); ok {
					scribbleParts(found.Parts)
				}
			}
		}
		var bodies []string
		for _, req := range reqs() {
			bodies = append(bodies, string(req.Body))
		}
		var stored []session.Data
		places := map[string]string{}
		for i, e := range in.Session.Branch() {
			places[e.ID] = fmt.Sprint(i)
			switch data := e.Data.(type) {
			case session.Response:
				data.Took = 0
				e.Data = data
			case session.ToolStart:
				data.Entry, data.RunKey = places[data.Entry], ""
				e.Data = data
			case session.Item:
				data.Answers = places[data.Answers]
				e.Data = data
			case session.Stop:
				for i, p := range data.Pending {
					data.Pending[i].Entry = places[p.Entry]
				}
				for i, c := range data.Suspended {
					data.Suspended[i].Entry = places[c.Entry]
				}
			}
			stored = append(stored, e.Data)
		}
		for i, p := range result.Pending {
			result.Pending[i].Entry = places[p.Entry]
		}
		for i, c := range result.Suspended {
			result.Suspended[i].Entry = places[c.Entry]
		}
		return bodies, result, stored
	}
	bodies, result, stored := answer(t, false)
	spoiledBodies, spoiledResult, spoiledStored := answer(t, true)
	if len(bodies) != 2 || !slices.Equal(spoiledBodies, bodies) {
		t.Errorf("requests after the host changed its events and items = %q, want %q", spoiledBodies, bodies)
	}
	if _, ok := result.Response.Output[0].(protocol.Reasoning); !ok {
		t.Errorf("the last response starts with %T, want its reasoning", result.Response.Output[0])
	}
	if len(result.Pending) != 1 || result.Pending[0].Always == nil || len(result.Suspended) != 1 || !reflect.DeepEqual(spoiledResult, result) {
		t.Errorf("result after the host changed its events = %+v, want %+v", spoiledResult, result)
	}
	if len(stored) == 0 || !reflect.DeepEqual(spoiledStored, stored) {
		t.Errorf("the session after the host changed its events and items = %+v, want %+v", spoiledStored, stored)
	}
}

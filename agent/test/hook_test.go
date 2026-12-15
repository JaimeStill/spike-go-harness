package agent_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func sentTexts(req aitest.ChatRequest) []string {
	out := make([]string, 0, len(req.Messages))
	for _, m := range req.Messages {
		out = append(out, m.Role+": "+m.Text)
	}
	return out
}

func TestHooksRunInListOrderEachSeeingTheLastOnesChange(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	var seen []string
	first := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		seen = append(seen, "first sees model "+req.Model)
		req.Model, req.Instructions = "edited", "first"
		return []protocol.Item{user("from first")}, nil, nil
	}
	second := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		seen = append(seen, "second sees model "+req.Model+", input "+strings.Join(texts(req.Input), " | "))
		req.Instructions += ", then second"
		return []protocol.Item{user("from second")}, nil, nil
	}
	in := hi(t)
	in.Input = []protocol.Item{user("input")}
	r := answered(t, agent.Agent{
		Hooks:  []hook.Hooks{{BeforeModel: first}, {}, {BeforeModel: second}},
		Client: client, Model: "agent", MaxCalls: 1,
	}.Run(t.Context(), in))
	want := []string{"first sees model agent", "second sees model edited, input hi | input | from first"}
	if !slices.Equal(seen, want) {
		t.Errorf("the hooks saw %q, want %q", seen, want)
	}
	if len(reqs()) != 1 {
		t.Fatalf("model calls = %d, want 1", len(reqs()))
	}
	sent := reqs()[0]
	wantSent := []string{"system: first, then second", "user: hi", "user: input", "user: from first", "user: from second"}
	if got := sentTexts(sent); sent.Model != "edited" || !slices.Equal(got, wantSent) {
		t.Errorf("sent model %q with %q, want edited with %q", sent.Model, got, wantSent)
	}
	if got, want := texts(r.turns[0].Input), []string{"input", "from first", "from second"}; !slices.Equal(got, want) {
		t.Errorf("the turn's input = %q, want %q", got, want)
	}
	if got, want := texts(in.Session.Items()), []string{"hi", "input", "from first", "from second", "Done."}; !slices.Equal(got, want) {
		t.Errorf("the session holds %q, want %q", got, want)
	}
}

func TestAHooksEditIsSentForItsCallAloneAndNotStored(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done."))
	edit := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		if call != 1 {
			return nil, nil, nil
		}
		first := req.Input[0].(protocol.Message)
		first.Content[0] = protocol.InputText{Text: "edited hi"}
		req.Model, req.Tools = "edited", nil
		return nil, nil, nil
	}
	in := hi(t)
	answered(t, agent.Agent{
		Hooks:  []hook.Hooks{{BeforeModel: edit}},
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
	}.Run(t.Context(), in))
	if len(reqs()) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs()))
	}
	first, second := reqs()[0], reqs()[1]
	if first.Model != "edited" || first.Messages[0].Text != "edited hi" || members(t, first.Body)["tools"] != nil {
		t.Errorf("the first request sent model %q, first message %q, tools %s, want the edits", first.Model, first.Messages[0].Text, members(t, first.Body)["tools"])
	}
	if second.Model != "agent" || second.Messages[0].Text != "hi" || members(t, second.Body)["tools"] == nil {
		t.Errorf("the second request sent model %q, first message %q, tools %s, want none of the first call's edits", second.Model, second.Messages[0].Text, members(t, second.Body)["tools"])
	}
	if got := texts(in.Session.Items())[0]; got != "hi" {
		t.Errorf("the session's first item = %q, want hi, unedited", got)
	}
}

func TestAHooksEditHoldsForItsCallsRepeats(t *testing.T) {
	client, reqs := serve(t, unparsed(500, "peg-native"), toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done."))
	var calls []int
	edit := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		calls = append(calls, call)
		if call == 1 {
			req.Model = "edited"
		}
		return nil, nil, nil
	}
	r := answered(t, agent.Agent{
		Hooks:  []hook.Hooks{{BeforeModel: edit}},
		Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 1, Trusted: sources(lookup(new([]string))),
	}.Run(t.Context(), hi(t)))
	if len(r.repeats) != 1 || !slices.Equal(calls, []int{1, 2}) {
		t.Fatalf("repeats %d, hook calls %v, want one repeat and the hook once a model call", len(r.repeats), calls)
	}
	var models []string
	for _, req := range reqs() {
		models = append(models, req.Model)
	}
	if want := []string{"edited", "edited", "agent"}; !slices.Equal(models, want) {
		t.Errorf("the requests' models = %q, want %q", models, want)
	}
}

func TestTheFinalToolsChoiceIsAppliedAfterTheHooks(t *testing.T) {
	cases := map[string]struct {
		final string
		want  string
	}{
		"with a final tool":  {final: "submit", want: `"required"`},
		"with no final tool": {want: `"none"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "submit", `{}`}), textReply(t, "Done."))
			choose := func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
				req.ToolChoice = protocol.ToolChoiceNone
				return nil, nil, nil
			}
			answered(t, agent.Agent{
				Hooks:  []hook.Hooks{{BeforeModel: choose}},
				Client: client, Model: "agent", MaxCalls: 2, FinalTool: c.final, Trusted: sources(submit(new([]string))),
			}.Run(t.Context(), hi(t)))
			if got := string(members(t, reqs()[0].Body)["tool_choice"]); got != c.want {
				t.Errorf("tool_choice = %s, want %s", got, c.want)
			}
		})
	}
}

func TestAHookFindsWhatCameBeforeItInTheSession(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	shot := looking(protocol.InputText{Text: "a screenshot"}, picture("image/webp", "screen"))
	asked := looking(protocol.InputText{Text: "look and listen"}, picture("image/png", "photo"), clip("speech"))
	viewed := []protocol.Item{
		protocol.FunctionCall{CallID: "h1", Name: "view", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "h1", OutputParts: []protocol.ContentPart{picture("image/gif", "file")}},
	}
	_, w, in := watching(t, user("hi"))
	in.Input = []protocol.Item{asked}
	var steps []string
	type view struct {
		session, request []protocol.Item
	}
	var views []view
	reading := func(step string, items ...protocol.Item) hook.Hooks {
		return hook.Hooks{BeforeModel: func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
			steps = append(steps, step)
			views = append(views, view{wholeItems(t, in.Session), slices.Clone(req.Input)})
			return items, nil, nil
		}}
	}
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Hooks: []hook.Hooks{reading("first", viewed...), reading("second"), reading("third", user("queued"))}}
	r := answered(t, handling(a.Await(t.Context(), in, starting("shot", func(context.Context) []protocol.Item { return []protocol.Item{shot} })), func(e agent.Event) {
		steps = append(steps, kind(e))
	}))
	if got, want := steps[slices.Index(steps, "appended 3"):], []string{"appended 3", "first", "appended 2", "second", "third", "appended 1"}; !slices.Equal(got[:min(len(want), len(got))], want) {
		t.Errorf("the steps = %q, want %q first", got, want)
	}
	checkBatches(t, w, []string{"begin", "item", "item"}, []string{"item", "item"}, []string{"item"}, []string{"item", "response", "end"})
	sent := []protocol.Item{
		user("hi"),
		looking(protocol.InputText{Text: "a screenshot"}, protocol.InputText{Text: imageNote(1)}),
		looking(protocol.InputText{Text: "look and listen"}, protocol.InputText{Text: imageNote(2)}, protocol.InputText{Text: clipNote(1)}),
		viewed[0],
		protocol.FunctionCallOutput{CallID: "h1", Output: imageNote(3)},
	}
	stored := append([]protocol.Item{user("hi"), shot, asked}, viewed...)
	want := []view{{stored[:3], sent[:3]}, {stored, sent}, {stored, sent}}
	if !reflect.DeepEqual(views, want) {
		t.Errorf("the hooks found %+v, want the items as given in the session and as sent in the request, %+v", views, want)
	}
	if got, want := r.turns[0].Input, append(slices.Clone(stored[1:]), user("queued")); !reflect.DeepEqual(got, want) {
		t.Errorf("the turn's input = %+v, want %+v", got, want)
	}
	if len(reqs()) != 1 {
		t.Errorf("model calls = %d, want 1", len(reqs()))
	}
}

func TestAHookThatFailsKeepsWhatWasStoredBeforeIt(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		fail   func(cancel func()) ([]protocol.Item, error)
		err    error
		raises any
		want   session.Outcome
	}{
		"with an error": {
			fail: func(func()) ([]protocol.Item, error) { return []protocol.Item{user("dropped")}, boom },
			err:  boom, want: session.Failed,
		},
		"with a panic": {
			fail:   func(func()) ([]protocol.Item, error) { panic(boom) },
			raises: boom, want: session.Failed,
		},
		"cancelled, returning its items": {
			fail: func(cancel func()) ([]protocol.Item, error) { cancel(); return []protocol.Item{user("dropped")}, nil },
			err:  context.Canceled, want: session.Cancelled,
		},
		"cancelled, returning an error": {
			fail: func(cancel func()) ([]protocol.Item, error) { cancel(); return nil, context.Canceled },
			err:  context.Canceled, want: session.Cancelled,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			s, w, in := watching(t, user("hi"))
			in.Input = []protocol.Item{user("input")}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			queue := func(context.Context, int, *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
				return []protocol.Item{user("queued")}, nil, nil
			}
			fail := func(context.Context, int, *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
				items, err := c.fail(cancel)
				return items, nil, err
			}
			never := func(context.Context, int, *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
				t.Error("the hook after the failed one ran")
				return nil, nil, nil
			}
			a := agent.Agent{Hooks: []hook.Hooks{{BeforeModel: queue}, {BeforeModel: fail}, {BeforeModel: never}}, Client: client, Model: "agent", MaxCalls: 1}
			r, raised := raising(t, a.Run(ctx, in))
			if raised != c.raises || !errors.Is(r.err, c.err) || len(reqs()) != 0 {
				t.Errorf("raised %v, error %v after %d model calls, want %v and %v after none", raised, r.err, len(reqs()), c.raises, c.err)
			}
			checkBatches(t, w, []string{"begin", "item"}, []string{"item"}, []string{"end"})
			checkOneAnswer(t, s, in, 1, c.want)
			checkHolds(t, s, in.Session.ID(), "hi", "input", "queued")

			a.Hooks = nil
			answered(t, a.Run(t.Context(), agent.Answer{Session: open(t, s, in.Session.ID())}))
			if got, want := sentTexts(reqs()[0]), []string{"user: hi", "user: input", "user: queued"}; !slices.Equal(got, want) {
				t.Errorf("running again with no input sent %q, want %q", got, want)
			}
		})
	}
}

func TestAHookErrorAtALaterCallFailsTheAnswerAndNamesTheHook(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "never"))
	boom := errors.New("boom")
	s, _, in := watching(t, user("hi"))
	queue := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		return []protocol.Item{user("queued")}, nil, nil
	}
	fail := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		if call == 2 {
			return nil, nil, boom
		}
		return nil, nil, nil
	}
	r := collect(t, agent.Agent{
		Hooks:  []hook.Hooks{{BeforeModel: queue}, {BeforeModel: fail}},
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
	}.Run(t.Context(), in))
	if !errors.Is(r.err, boom) || !strings.Contains(r.err.Error(), "hook 1") || !strings.Contains(r.err.Error(), "model call 2") {
		t.Errorf("error = %v, want boom wrapped with hook 1 and model call 2", r.err)
	}
	if len(reqs()) != 1 {
		t.Errorf("model calls = %d, want the first alone", len(reqs()))
	}
	checkOneAnswer(t, s, in, 1, session.Failed)
	checkHolds(t, s, in.Session.ID(), "hi", "queued", "?", "?", "queued")
}

func TestAHookPanicIsRaisedOnceTheFailedEndIsStored(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "never"))
	boom := errors.New("boom")
	s, _, in := watching(t, user("hi"))
	panicking := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		if call == 2 {
			panic(boom)
		}
		return nil, nil, nil
	}
	r, raised := raising(t, agent.Agent{
		Hooks:  []hook.Hooks{{BeforeModel: panicking}},
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
	}.Run(t.Context(), in))
	if raised != boom || r.err != nil || len(reqs()) != 1 {
		t.Fatalf("raised %v, error %v, model calls %d, want the hook's panic after the first call", raised, r.err, len(reqs()))
	}
	checkOneAnswer(t, s, in, 1, session.Failed)
	if got, want := texts(open(t, s, in.Session.ID()).Items()), []string{"hi", "?", "?"}; !slices.Equal(got, want) {
		t.Errorf("the stored session holds %q, want %q: the first turn alone", got, want)
	}
}

func TestEveryAnswerCallsTheAgentsHooks(t *testing.T) {
	queue := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		return []protocol.Item{user("queued")}, nil, nil
	}
	cases := map[string]func(*testing.T, agent.Agent, agent.Answer) events{
		"Run": func(t *testing.T, a agent.Agent, in agent.Answer) events { return a.Run(t.Context(), in) },
		"Resume": func(t *testing.T, a agent.Agent, in agent.Answer) events {
			hooks := a.Hooks
			a.Hooks = nil
			stopped := answered(t, a.Run(t.Context(), in))
			if len(stopped.result.Pending) != 1 {
				t.Fatalf("the first answer's result = %+v, want one call pending", stopped.result)
			}
			a.Hooks = hooks
			return a.Resume(t.Context(), in, approving(t, in.Session, "c1"))
		},
		"Await": func(t *testing.T, a agent.Agent, in agent.Answer) events {
			released := make(chan struct{})
			close(released)
			return a.Await(t.Context(), in, starting("child", until(released, user("result"))))
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			var replies []aitest.Reply
			if name == "Resume" {
				replies = append(replies, toolReply(t, call{"c1", "fetch", `{}`}))
			}
			client, reqs := serve(t, append(replies, textReply(t, "Done."))...)
			a := agent.Agent{
				Hooks:  []hook.Hooks{{BeforeModel: queue}},
				Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(fetch(new([]string), tool.Facts{})),
			}
			answered(t, run(t, a, hi(t)))
			last := reqs()[len(reqs())-1]
			if got := last.Messages[len(last.Messages)-1]; got.Role != "user" || got.Text != "queued" {
				t.Errorf("the last request ends with %+v, want the hook's item", got)
			}
		})
	}
}

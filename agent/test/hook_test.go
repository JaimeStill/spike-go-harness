package agent_test

import (
	"context"
	"errors"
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
	first := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, error) {
		seen = append(seen, "first sees model "+req.Model)
		req.Model, req.Instructions = "edited", "first"
		return []protocol.Item{user("from first")}, nil
	}
	second := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, error) {
		seen = append(seen, "second sees model "+req.Model+", input "+strings.Join(texts(req.Input), " | "))
		req.Instructions += ", then second"
		return []protocol.Item{user("from second")}, nil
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
	edit := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, error) {
		if call != 1 {
			return nil, nil
		}
		first := req.Input[0].(protocol.Message)
		first.Content[0] = protocol.InputText{Text: "edited hi"}
		req.Model, req.Tools = "edited", nil
		return nil, nil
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
	edit := func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, error) {
		calls = append(calls, call)
		if call == 1 {
			req.Model = "edited"
		}
		return nil, nil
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
			choose := func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, error) {
				req.ToolChoice = protocol.ToolChoiceNone
				return nil, nil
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

func TestAHookErrorFailsTheAnswerAndStoresNoneOfItsCallsInput(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "never"))
	boom := errors.New("boom")
	s, _, in := watching(t, user("hi"))
	queue := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, error) {
		return []protocol.Item{user("queued")}, nil
	}
	fail := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, error) {
		if call == 2 {
			return nil, boom
		}
		return nil, nil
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
	if got, want := texts(open(t, s, in.Session.ID()).Items()), []string{"hi", "queued", "?", "?"}; !slices.Equal(got, want) {
		t.Errorf("the stored session holds %q, want %q: the first call's input, the call, and its output, and none of the second call's", got, want)
	}
}

func TestAHookPanicIsRaisedOnceTheFailedEndIsStored(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "never"))
	boom := errors.New("boom")
	s, _, in := watching(t, user("hi"))
	panicking := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, error) {
		if call == 2 {
			panic(boom)
		}
		return nil, nil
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
	queue := func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, error) {
		return []protocol.Item{user("queued")}, nil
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

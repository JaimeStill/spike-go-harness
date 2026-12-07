package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func TestRunAnswersWithoutToolCalls(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Hello there"))
	var none []string
	r := answered(t, agent.Agent{
		Client:       client,
		Model:        "agent",
		Instructions: "Answer briefly.",
		Trusted:      sources(lookup(&none)),
		MaxCalls:     4,
	}.Run(t.Context(), hi()))
	if got := r.result.Response.OutputText(); got != "Hello there" {
		t.Errorf("answer = %q, want %q", got, "Hello there")
	}
	if r.deltas != "Hello there" {
		t.Errorf("streamed deltas = %q, want %q", r.deltas, "Hello there")
	}
	if len(reqs()) != 1 {
		t.Fatalf("model calls = %d, want 1", len(reqs()))
	}
	req := reqs()[0]
	if req.Model != "agent" || !req.Stream {
		t.Errorf("request model %q stream %v, want agent, streamed", req.Model, req.Stream)
	}
	if len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[0].Text != "Answer briefly." ||
		req.Messages[1].Text != "hi" {
		t.Errorf("request messages = %+v, want the system prompt then hi", req.Messages)
	}
	if !strings.Contains(string(req.Body), `"lookup"`) {
		t.Errorf("request body declares no lookup tool: %s", req.Body)
	}
	if len(r.turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(r.turns))
	}
	turn := r.turns[0]
	if turn.Call != 1 || turn.Model != served || turn.Usage.TotalTokens != 15 || len(turn.ToolOutputs) != 0 ||
		len(turn.Output) != 1 || turn.Took <= 0 {
		t.Errorf("turn = %+v, want call 1 by %s, 15 tokens, one output, no tool outputs, a duration", turn, served)
	}
	if len(none) != 0 {
		t.Errorf("lookup ran %d times, want none", len(none))
	}
}

func TestRunToolRoundTrip(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"call-1", "lookup", `{"q":"mikoshi"}`}),
		textReply(t, "It is a shrine."),
	)
	var args []string
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&args)),
	}.Run(t.Context(), agent.Answer{Items: []protocol.Item{user("what is a mikoshi?")}}))
	if r.result.Response.OutputText() != "It is a shrine." {
		t.Errorf("answer = %q", r.result.Response.OutputText())
	}
	if len(args) != 1 || args[0] != `{"q":"mikoshi"}` {
		t.Errorf("lookup args = %q, want one call with {\"q\":\"mikoshi\"}", args)
	}
	if len(r.calls) != 1 || r.calls[0].Name != "lookup" || len(r.results) != 1 || text(r.results[0]) != "found" {
		t.Errorf("yielded calls %+v and results %+v, want lookup and found", r.calls, r.results)
	}
	if len(reqs()) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs()))
	}
	msgs := reqs()[1].Messages
	last := wireMessages(t, reqs()[1])[len(msgs)-1]
	if last.Role != "tool" || last.ToolCallID != "call-1" || msgs[len(msgs)-1].Text != "found" {
		t.Errorf("second request's last message = %+v, want lookup's output for call-1", last)
	}
	if len(r.turns) != 2 || len(r.turns[0].ToolOutputs) != 1 || r.turns[0].ToolOutputs[0].CallID != "call-1" ||
		r.turns[1].Call != 2 || len(r.turns[1].ToolOutputs) != 0 {
		t.Fatalf("turns = %+v, want a tool turn then an answer", r.turns)
	}
	items := r.turns[0].Items()
	if len(items) != 2 {
		t.Fatalf("first turn's items = %d, want the call and its output", len(items))
	}
	if _, ok := items[0].(protocol.FunctionCall); !ok {
		t.Errorf("first turn's first item = %T, want a FunctionCall", items[0])
	}
	if _, ok := items[1].(protocol.FunctionCallOutput); !ok {
		t.Errorf("first turn's second item = %T, want a FunctionCallOutput", items[1])
	}
}

func TestRunRefusesBadCallsAsErrorOutputs(t *testing.T) {
	client, _ := serve(t,
		toolReply(t,
			call{"call-1", "missing", `{}`},
			call{"call-2", "lookup", `{"q":`},
			call{"call-3", "lookup", `["q"]`},
			call{"call-4", "failing", `{}`},
		),
		textReply(t, "Sorry."),
	)
	var args []string
	failing := tool.Tool{
		Name:  "failing",
		Facts: tool.Facts{ReadOnly: true},
		Run: func(context.Context, tool.Call) (tool.Result, error) {
			return tool.Result{}, errors.New("index unavailable")
		},
	}
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&args), failing),
	}.Run(t.Context(), hi()))
	if r.result.Response.OutputText() != "Sorry." {
		t.Errorf("answer = %q, want the answer to go on to Sorry.", r.result.Response.OutputText())
	}
	if len(args) != 0 {
		t.Errorf("lookup ran with %q, want malformed arguments refused before it runs", args)
	}
	if len(r.turns) != 2 || len(r.turns[0].ToolOutputs) != 4 {
		t.Fatalf("turns = %+v, want four error outputs then an answer", r.turns)
	}
	if fc, ok := r.turns[0].Output[1].(protocol.FunctionCall); !ok || fc.Arguments != `"{\"q\":"` {
		t.Errorf("second call = %+v, want its malformed arguments kept as a JSON string", r.turns[0].Output[1])
	}
	wants := []string{`unknown tool "missing"`, "malformed arguments", "malformed arguments", "index unavailable"}
	ids := []string{"call-1", "call-2", "call-3", "call-4"}
	for i, out := range r.turns[0].ToolOutputs {
		if msg := errorText(t, out.Output); !strings.Contains(msg, wants[i]) {
			t.Errorf("output %d = %q, want it to name %s", i, msg, wants[i])
		}
		if out.CallID != ids[i] {
			t.Errorf("output %d answers %q, want %q", i, out.CallID, ids[i])
		}
	}
}

func TestRunRefusesACallWhoseNormalizeErrorHasNoText(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"call-1", "lookup", `{}`}), textReply(t, "Sorry."))
	var args []string
	silent := lookup(&args)
	silent.Normalize = func(context.Context, jsontext.Value) (jsontext.Value, error) {
		return nil, errors.New("")
	}
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(silent),
	}.Run(t.Context(), hi()))
	if len(r.turns) != 2 || len(r.turns[0].ToolOutputs) != 1 || len(args) != 0 {
		t.Fatalf("turns = %+v, tool runs %d, want one error output, then an answer, and no run", r.turns, len(args))
	}
	if got := r.turns[0].ToolOutputs[0].Output; got != `{"error":""}` {
		t.Errorf("output = %s, want an error with no text", got)
	}
}

func TestRunEndsAtMaxCalls(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"call-1", "lookup", `{"q":"again"}`}))
	var args []string
	r := collect(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 3,
		Trusted: sources(lookup(&args)),
	}.Run(t.Context(), hi()))
	if !errors.Is(r.err, agent.ErrMaxCalls) {
		t.Fatalf("error = %v, want ErrMaxCalls", r.err)
	}
	if len(reqs()) != 3 || len(r.turns) != 3 || len(args) != 3 {
		t.Errorf("model calls %d, turns %d, tool runs %d, want 3 each", len(reqs()), len(r.turns), len(args))
	}
}

func TestRunCancelledMidCall(t *testing.T) {
	gate := new(aitest.Gate)
	held := textReply(t, "never")
	held.Hold, held.HoldAfter = gate, 1
	client, _ := serve(t, held)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		defer cancel()
		gate.Await(t, 1)
	}()
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2}.Run(ctx, hi()))
	if !errors.Is(r.err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", r.err)
	}
	if len(r.turns) != 0 {
		t.Errorf("turns = %d, want none for the unfinished call", len(r.turns))
	}
}

func TestRunCancelledMidTool(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"call-1", "slow", `{}`}))
	for answer := range 20 {
		ctx, cancel := context.WithCancel(t.Context())
		slow := tool.Tool{
			Name:  "slow",
			Facts: tool.Facts{ReadOnly: true},
			Run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
				cancel()
				<-ctx.Done()
				return tool.Result{}, ctx.Err()
			},
		}
		r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(slow)}.Run(ctx, hi()))
		if !errors.Is(r.err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", r.err)
		}
		if len(r.results) != 0 || len(r.turns) != 0 || len(reqs()) != answer+1 {
			t.Fatalf("answer %d: results %d, turns %d, model calls in all %d, want no result, no turn, and one call an answer",
				answer+1, len(r.results), len(r.turns), len(reqs()))
		}
	}
}

func TestRunBeforeAddsItems(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"call-1", "lookup", `{"q":"x"}`}),
		textReply(t, "Both answered."),
	)
	var args []string
	var calls []int
	in := hi()
	in.Before = func(_ context.Context, call int) ([]protocol.Item, error) {
		calls = append(calls, call)
		if call == 2 {
			return []protocol.Item{user("and another thing")}, nil
		}
		return nil, nil
	}
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&args)),
	}.Run(t.Context(), in))
	if !slices.Equal(calls, []int{1, 2}) {
		t.Errorf("Before called with %v, want 1 then 2", calls)
	}
	if len(reqs()) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs()))
	}
	msgs := reqs()[1].Messages
	if n := len(msgs); n < 2 || msgs[n-2].Role != "tool" || msgs[n-1].Role != "user" || msgs[n-1].Text != "and another thing" {
		t.Errorf("second request's messages = %+v, want the queued message after the tool output", msgs)
	}
	if len(r.turns) != 2 || len(r.turns[0].Input) != 0 || len(r.turns[1].Input) != 1 {
		t.Fatalf("turns = %+v, want the added message on the second turn's input", r.turns)
	}
	if items := r.turns[1].Items(); len(items) != 2 {
		t.Errorf("second turn's items = %d, want the added message and the answer", len(items))
	}
}

func TestRunBeforeErrorEndsAnswer(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	boom := errors.New("queue unavailable")
	in := hi()
	in.Before = func(context.Context, int) ([]protocol.Item, error) { return nil, boom }
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2}.Run(t.Context(), in))
	if !errors.Is(r.err, boom) {
		t.Fatalf("error = %v, want the Before error", r.err)
	}
	if len(reqs()) != 0 {
		t.Errorf("model calls = %d, want none", len(reqs()))
	}
}

func TestRunOverAnUnansweredCall(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2}.Run(t.Context(), agent.Answer{Items: []protocol.Item{
		user("hi"), protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`},
	}}))
	if !errors.Is(r.err, agent.ErrPending) {
		t.Fatalf("error = %v, want ErrPending", r.err)
	}
	if len(r.events) != 0 || len(reqs()) != 0 {
		t.Errorf("events %d, model calls %d, want none", len(r.events), len(reqs()))
	}
}

func TestRunResumeAndAwaitRequireFields(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	cases := map[string]struct {
		agent agent.Agent
		want  string
	}{
		"client":    {agent.Agent{Model: "agent", MaxCalls: 1}, "a Client"},
		"model":     {agent.Agent{Client: client, MaxCalls: 1}, "a Model"},
		"max calls": {agent.Agent{Client: client, Model: "agent"}, "a positive MaxCalls"},
		"trusted source": {agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: []tool.Source{nil}},
			"a source at Trusted[0]"},
		"untrusted source": {agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Untrusted: []tool.Source{tool.List{}, nil}},
			"a source at Untrusted[1]"},
	}
	methods := map[string]func(agent.Agent){
		"Run":    func(a agent.Agent) { a.Run(t.Context(), hi()) },
		"Resume": func(a agent.Agent) { a.Resume(t.Context(), hi(), nil) },
		"Await": func(a agent.Agent) {
			a.Await(t.Context(), hi(), func(context.Context) error { return nil })
		},
	}
	for method, start := range methods {
		for name, c := range cases {
			t.Run(method+" "+name, func(t *testing.T) {
				want := "agent: Agent." + method + " requires " + c.want
				defer func() {
					if got := recover(); got != want {
						t.Errorf("panic = %v, want %q", got, want)
					}
				}()
				start(c.agent)
			})
		}
	}
}

func TestRunToolCarriesTheCallAndItsResultParts(t *testing.T) {
	parts := func(parts ...protocol.ContentPart) tool.Result { return tool.Result{Parts: parts} }
	cases := map[string]struct {
		result tool.Result
		sent   []protocol.ContentPart
		wire   string
		err    string
	}{
		"parts":              {result: parts(protocol.InputText{Text: "one"}, protocol.InputText{Text: "two"}), sent: parts(protocol.InputText{Text: "one"}, protocol.InputText{Text: "two"}).Parts, wire: `[{"type":"text","text":"one"},{"type":"text","text":"two"}]`},
		"empty":              {result: tool.Result{}, wire: `""`},
		"some empty text":    {result: parts(protocol.InputText{}, protocol.InputText{Text: "one"}, protocol.InputText{}, protocol.InputText{Text: " "}), sent: parts(protocol.InputText{Text: "one"}, protocol.InputText{Text: " "}).Parts, wire: `[{"type":"text","text":"one"},{"type":"text","text":" "}]`},
		"image after empty":  {result: parts(protocol.InputText{}, protocol.InputImage{ImageURL: "https://example.com/a.png"}), err: "part 1 is protocol.InputImage"},
		"image":              {result: parts(protocol.InputText{Text: "one"}, protocol.InputImage{ImageURL: "https://example.com/a.png"}), err: "part 1 is protocol.InputImage"},
		"no part":            {result: parts(nil), err: "part 0 is <nil>"},
		"latin-1":            {result: tool.Text("caf\xe9"), err: "part 0 is text that isn't valid UTF-8"},
		"latin-1 after text": {result: parts(protocol.InputText{Text: "café"}, protocol.InputText{Text: "caf\xe9"}), err: "part 1 is text that isn't valid UTF-8"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "draw", ""}), textReply(t, "Done."))
			var got tool.Call
			draw := tool.Tool{Name: "draw", Facts: tool.Facts{ReadOnly: true}, Run: func(_ context.Context, call tool.Call) (tool.Result, error) {
				got = call
				return c.result, nil
			}}
			r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(draw)}.Run(t.Context(), hi()))
			if got.ID != "c1" || string(got.Arguments) != "{}" || got.Scratch != nil {
				t.Errorf("call = %+v, want id c1, empty arguments, and no scratch", got)
			}
			if r.result.Response.OutputText() != "Done." || len(reqs()) != 2 {
				t.Fatalf("answer %q after %d model calls, want Done. after 2", r.result.Response.OutputText(), len(reqs()))
			}
			out := r.turns[0].ToolOutputs[0]
			msgs := wireMessages(t, reqs()[1])
			last := msgs[len(msgs)-1]
			if c.err != "" {
				if msg := errorText(t, out.Output); !strings.Contains(msg, c.err) || len(out.OutputParts) != 0 {
					t.Errorf("output = %+v, want an error naming %q", out, c.err)
				}
				if sent := sentText(t, last); last.Role != "tool" || sent != out.Output {
					t.Errorf("sent output = %s: %s, want the error output %s", last.Role, sent, out.Output)
				}
				return
			}
			if out.Output != "" || !slices.Equal(out.OutputParts, c.sent) {
				t.Errorf("output = %+v, want parts %+v", out, c.sent)
			}
			if last.Role != "tool" || string(last.Content) != c.wire {
				t.Errorf("sent output = %s: %s, want %s", last.Role, last.Content, c.wire)
			}
		})
	}
}

func TestUnansweredTakesACallIDReusedAfterItsAnswerAsPending(t *testing.T) {
	first := protocol.FunctionCall{CallID: "c1", Name: "fetch", Arguments: `{"target":"a"}`}
	again := protocol.FunctionCall{CallID: "c1", Name: "fetch", Arguments: `{"target":"b"}`}
	other := protocol.FunctionCall{CallID: "c2", Name: "fetch", Arguments: `{}`}
	items := []protocol.Item{
		user("hi"), first, protocol.FunctionCallOutput{CallID: "c1", Output: `{}`},
		again, other, protocol.FunctionCallOutput{CallID: "c2", Output: `{}`},
	}
	got := agent.Unanswered(items)
	if len(got) != 1 || got[0].Arguments != again.Arguments {
		t.Fatalf("unanswered = %+v, want the reused c1 of the later turn alone", got)
	}
}

package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func rewriting(seen *[]string, args string) func(context.Context, protocol.FunctionCall, *string) error {
	return func(_ context.Context, fc protocol.FunctionCall, made *string) error {
		*seen = append(*seen, fc.CallID+" "+*made)
		*made = args
		return nil
	}
}

func replacing(seen *[]string, with string) func(context.Context, protocol.FunctionCall, *protocol.FunctionCallOutput) error {
	return func(_ context.Context, fc protocol.FunctionCall, out *protocol.FunctionCallOutput) error {
		*seen = append(*seen, fc.CallID+" "+text(*out))
		*out = protocol.FunctionCallOutput{CallID: "renamed", OutputParts: []protocol.ContentPart{protocol.InputText{Text: with}}}
		return nil
	}
}

func sentCallArguments(t *testing.T, req aitest.ChatRequest) []string {
	t.Helper()
	var body struct {
		Messages []struct {
			ToolCalls []struct {
				Function struct {
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, m := range body.Messages {
		for _, c := range m.ToolCalls {
			sent = append(sent, c.Function.Arguments)
		}
	}
	return sent
}

func sentToolTexts(req aitest.ChatRequest) []string {
	var sent []string
	for _, m := range req.Messages {
		if m.Role == "tool" {
			sent = append(sent, m.Text)
		}
	}
	return sent
}

func storedStarts(s *session.Session) []string {
	var starts []string
	for _, e := range s.Branch() {
		if start, ok := e.Data.(session.ToolStart); ok {
			starts = append(starts, string(start.Arguments))
		}
	}
	return starts
}

func storedOutputs(s *session.Session) []string {
	var outs []string
	for _, e := range s.Branch() {
		item, _ := e.Data.(session.Item)
		if out, ok := item.Item.(protocol.FunctionCallOutput); ok {
			outs = append(outs, out.CallID+" "+text(out))
		}
	}
	return outs
}

func TestBeforeToolRewritesWhatNormalizeThePolicyTheStartAndTheRunTake(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "look", `{"q":"made"}`}), textReply(t, "Done."))
	var seen, normalized, decided, ran []string
	look := tool.Tool{
		Name: "look", Run: returning("looked", &ran),
		Normalize: func(_ context.Context, args jsontext.Value) (jsontext.Value, error) {
			normalized = append(normalized, string(args))
			return jsontext.Value(strings.Replace(string(args), "second", "normal", 1)), nil
		},
	}
	in := hi(t)
	r := answered(t, agent.Agent{
		Hooks: []hook.Hooks{
			{BeforeTool: rewriting(&seen, `{"q":"first"}`)},
			{},
			{BeforeTool: rewriting(&seen, `{"q":"second"}`)},
		},
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look),
		Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
			decided = append(decided, string(pc.Arguments))
			return policy.Allow, nil
		}),
	}.Run(t.Context(), in))
	if want := []string{`c1 {"q":"made"}`, `c1 {"q":"first"}`}; !slices.Equal(seen, want) {
		t.Errorf("the hooks saw %q, want %q: the model's own, then the first hook's", seen, want)
	}
	if want := []string{`{"q":"second"}`}; !slices.Equal(normalized, want) {
		t.Errorf("Normalize saw %q, want %q", normalized, want)
	}
	normal := []string{`{"q":"normal"}`}
	if !slices.Equal(decided, normal) || !slices.Equal(ran, normal) || !slices.Equal(storedStarts(in.Session), normal) {
		t.Errorf("the policy saw %q, the run %q, the stored start %q, want %q", decided, ran, storedStarts(in.Session), normal)
	}
	if len(r.calls) != 1 || r.calls[0].Arguments != `{"q":"made"}` || r.turns[0].Output[0].(protocol.FunctionCall).Arguments != `{"q":"made"}` {
		t.Errorf("the ToolCall %+v and the turn's output %+v, want the model's own arguments", r.calls, r.turns[0].Output)
	}
	if got := sentCallArguments(t, reqs()[1]); !slices.Equal(got, []string{`{"q":"made"}`}) {
		t.Errorf("the second request sent the call with %q, want the model's own arguments", got)
	}
}

func TestAfterToolReplacesWhatIsStoredSentAndYielded(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "Done."))
	var seen []string
	in := hi(t)
	r := answered(t, agent.Agent{
		Hooks: []hook.Hooks{
			{AfterTool: replacing(&seen, "redacted")},
			{AfterTool: replacing(&seen, "redacted twice")},
		},
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string))),
	}.Run(t.Context(), in))
	if want := []string{"c1 found", "c1 redacted"}; !slices.Equal(seen, want) {
		t.Errorf("the hooks saw %q, want %q: the tool's output, then the first hook's", seen, want)
	}
	if len(r.results) != 1 || r.results[0].CallID != "c1" || text(r.results[0]) != "redacted twice" {
		t.Errorf("the ToolResults carry %+v, want c1's output as the last hook left it", r.results)
	}
	if got := outputs(r.turns[0]); got["c1"] != "redacted twice" {
		t.Errorf("the turn's outputs = %v, want the replacement", got)
	}
	if got, want := storedOutputs(in.Session), []string{"c1 redacted twice"}; !slices.Equal(got, want) {
		t.Errorf("the session holds %q, want %q", got, want)
	}
	if got := sentToolTexts(reqs()[1]); !slices.Equal(got, []string{"redacted twice"}) {
		t.Errorf("the model was sent %q, want the replacement", got)
	}
}

func TestTheFinalToolsResultHoldsTheReplacedOutput(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "submit", `{}`}))
	r := answered(t, agent.Agent{
		Hooks:  []hook.Hooks{{AfterTool: replacing(new([]string), "replaced")}},
		Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submit(new([]string))),
	}.Run(t.Context(), hi(t)))
	if r.result.Final == nil || text(r.result.Final.Output) != "replaced" || r.result.Final.Output.CallID != "c1" {
		t.Errorf("the result's final = %+v, want c1 with the replaced output", r.result.Final)
	}
}

func TestNoToolHookTakesACallPastThePolicy(t *testing.T) {
	rules := policy.Rules{
		{Tool: "lookup", Effect: policy.Allow},
		{Tool: "lookup", Argument: "q", Values: []string{"secret"}, Effect: policy.Deny},
		{Tool: "lookup", Argument: "q", Values: []string{"careful"}, Effect: policy.Ask},
	}
	succeed := func(_ context.Context, _ protocol.FunctionCall, out *protocol.FunctionCallOutput) error {
		*out = protocol.FunctionCallOutput{OutputParts: []protocol.ContentPart{protocol.InputText{Text: "found"}}}
		return nil
	}
	t.Run("a rewrite the policy denies is denied", func(t *testing.T) {
		client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"open"}`}), textReply(t, "Done."))
		var looked []string
		in := hi(t)
		r := answered(t, agent.Agent{
			Hooks:  []hook.Hooks{{BeforeTool: rewriting(new([]string), `{"q":"secret"}`), AfterTool: succeed}},
			Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked)), Policy: rules,
		}.Run(t.Context(), in))
		if len(looked) != 0 || len(storedStarts(in.Session)) != 0 {
			t.Errorf("lookup ran with %q, starts %q, want the call denied", looked, storedStarts(in.Session))
		}
		if len(r.results) != 1 || text(r.results[0]) != "found" || !slices.Equal(sentToolTexts(reqs()[1]), []string{"found"}) {
			t.Errorf("results %+v, want the hook's replacement of the denial sent, and nothing run", r.results)
		}
	})
	t.Run("a rewrite the policy asks about waits, and runs as stored once approved", func(t *testing.T) {
		client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"open"}`}), textReply(t, "Done."))
		var looked, before, after []string
		in := hi(t)
		a := agent.Agent{
			Hooks: []hook.Hooks{{
				BeforeTool: rewriting(&before, `{"q":"careful"}`),
				AfterTool:  replacing(&after, "replaced"),
			}},
			Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(&looked)), Policy: rules,
		}
		stopped := answered(t, a.Run(t.Context(), in))
		if len(stopped.result.Pending) != 1 || string(stopped.result.Pending[0].Arguments) != `{"q":"careful"}` {
			t.Fatalf("the result's pending = %+v, want c1 asked with the rewritten arguments", stopped.result.Pending)
		}
		if len(looked) != 0 || len(after) != 0 || len(stopped.results) != 0 {
			t.Fatalf("lookup ran with %q, AfterTool saw %q, want neither for an asked call", looked, after)
		}
		before = nil
		r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
		if len(before) != 0 {
			t.Errorf("BeforeTool saw %q on the resume, want it not called again", before)
		}
		if !slices.Equal(looked, []string{`{"q":"careful"}`}) || !slices.Equal(storedStarts(in.Session), looked) {
			t.Errorf("lookup ran with %q, starts %q, want the stored rewrite", looked, storedStarts(in.Session))
		}
		if !slices.Equal(after, []string{"c1 found"}) || len(r.results) != 1 || text(r.results[0]) != "replaced" || lastText(reqs()[1]) != "replaced" {
			t.Errorf("AfterTool saw %q, results %+v, want the run's output replaced", after, r.results)
		}
	})
}

func TestAfterToolIsGivenEveryOutputTheAnswerStores(t *testing.T) {
	client, reqs := serve(t, toolReply(t,
		call{"c1", "nothing", `{}`},
		call{"c2", "look", `{}`},
		call{"c3", "lookup", `[]`},
		call{"c4", "lookup", `{"q":"secret"}`},
		call{"c5", "lookup", `{}`},
	), textReply(t, "Done."))
	look := tool.Tool{Name: "look", Normalize: func(context.Context, jsontext.Value) (jsontext.Value, error) {
		return nil, errors.New("no normal form")
	}, Run: returning("looked", new([]string))}
	var seen []string
	in := hi(t)
	r := answered(t, agent.Agent{
		Hooks:  []hook.Hooks{{AfterTool: replacing(&seen, "replaced")}},
		Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look, lookup(new([]string))),
		Policy: policy.Rules{{Tool: "lookup", Argument: "q", Values: []string{"secret"}, Effect: policy.Deny}, {Tool: "lookup", Effect: policy.Allow}},
	}.Run(t.Context(), in))
	wants := []string{"unknown tool", "no normal form", "not a JSON object", "denies", ""}
	if len(seen) != len(wants) {
		t.Fatalf("AfterTool saw %q, want one output of each call", seen)
	}
	for i, want := range wants {
		id, out, _ := strings.Cut(seen[i], " ")
		if want == "" {
			want = "found"
			if out != want {
				t.Errorf("AfterTool saw %s %s, want %s", id, out, want)
			}
			continue
		}
		if msg := errorText(t, out); !strings.Contains(msg, want) {
			t.Errorf("AfterTool saw %s %s, want an error with %q", id, msg, want)
		}
	}
	if got := sentToolTexts(reqs()[1]); len(got) != 5 || slices.ContainsFunc(got, func(s string) bool { return s != "replaced" }) || len(r.results) != 5 {
		t.Errorf("the model was sent %q, want every output replaced", got)
	}
}

func TestAfterToolIsGivenAPersonsDenialAndAnInterruption(t *testing.T) {
	waits, cutOff := made("c1", "lookup"), made("c2", "fetch")
	client, reqs := serve(t, textReply(t, "Done."))
	left := cutShort(t, waits, cutOff)
	left.then(t, left.started("c2", `{}`), session.Stop{Pending: []session.Pending{{Call: waits, Arguments: jsontext.Value(`{}`)}}})
	var before, after []string
	answered(t, agent.Agent{
		Hooks: []hook.Hooks{{
			BeforeTool: rewriting(&before, `{}`),
			AfterTool:  replacing(&after, "replaced"),
		}},
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(new([]string)), fetch(new([]string), tool.Facts{})),
	}.Resume(t.Context(), left.in, []agent.Decision{{Entry: left.entries["c1"], Note: "no"}}))
	if len(before) != 0 {
		t.Errorf("BeforeTool saw %q, want neither a denied call nor a cut-off one", before)
	}
	var got []string
	for _, seen := range after {
		id, out, _ := strings.Cut(seen, " ")
		got = append(got, id+" "+errorText(t, out))
	}
	if want := []string{"c1 the person denied the call", "c2 the call was interrupted and may have run"}; !slices.Equal(got, want) {
		t.Errorf("AfterTool saw %q, want %q", got, want)
	}
	if sent := sentToolTexts(reqs()[0]); !slices.Equal(sent, []string{"replaced", "replaced"}) {
		t.Errorf("the model was sent %q, want both outputs replaced", sent)
	}
}

func TestBeforeToolIsNotCalledForACallRerunOrCollected(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	reran, collected, never := made("c1", "rerun"), made("c2", "gather"), made("c3", "lookup")
	left := cutShort(t, reran, collected, never)
	left.then(t, left.started("c1", `{"q":"stored"}`), left.started("c2", `{"q":"stored"}`))
	var before, after, ran []string
	gather := collector(t, "gather", func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("collected"), nil })
	rerun := tool.Tool{Name: "rerun", Facts: tool.Facts{ReplaySafe: true}, Run: returning("reran", &ran)}
	answered(t, agent.Agent{
		Hooks: []hook.Hooks{{
			BeforeTool: rewriting(&before, `{"q":"rewritten"}`),
			AfterTool: func(_ context.Context, fc protocol.FunctionCall, out *protocol.FunctionCallOutput) error {
				after = append(after, fc.CallID+" "+text(*out))
				return nil
			},
		}},
		Client: client, Model: "agent", MaxCalls: 1, MaxReruns: 1, Trusted: sources(rerun, gather, lookup(&ran)),
	}.Run(t.Context(), left.in))
	if want := []string{"c3 {}"}; !slices.Equal(before, want) {
		t.Errorf("BeforeTool saw %q, want %q: the call that never started alone", before, want)
	}
	if want := []string{`{"q":"stored"}`, `{"q":"rewritten"}`}; !slices.Equal(ran, want) {
		t.Errorf("the tools ran with %q, want %q", ran, want)
	}
	if want := []string{"c1 reran", "c2 collected", "c3 found"}; !slices.Equal(after, want) {
		t.Errorf("AfterTool saw %q, want %q", after, want)
	}
}

func TestAfterToolIsNotGivenTheOutputsThatCloseAnAnswer(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		decide  error
		cancels bool
		want    []string
	}{
		"a failed answer":    {decide: boom, want: []string{"c1 replaced", "c2 " + failedNever, "c3 " + failedNever}},
		"a cancelled answer": {cancels: true, want: []string{"c1 replaced", "c2 replaced", "c3 " + cancelledNever}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{}`}, call{"c2", "breaks", `{}`}, call{"c3", "lookup", `{}`}), textReply(t, "never"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var seen []string
			breaks := tool.Tool{Name: "breaks", Run: func(context.Context, tool.Call) (tool.Result, error) {
				if c.cancels {
					cancel()
				}
				return tool.Text("ran"), nil
			}}
			in := hi(t)
			r := collect(t, agent.Agent{
				Hooks:  []hook.Hooks{{AfterTool: replacing(&seen, "replaced")}},
				Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)), breaks),
				Policy: policy.Func(func(_ context.Context, pc policy.Call) (policy.Effect, error) {
					if pc.Tool == "breaks" {
						return policy.Allow, c.decide
					}
					return policy.Allow, nil
				}),
			}.Run(ctx, in))
			if r.err == nil {
				t.Fatal("the answer succeeded, want it to break off")
			}
			if got := storedOutputs(in.Session); !slices.Equal(got, c.want) {
				t.Errorf("the session holds %q, want %q", got, c.want)
			}
			for _, s := range seen {
				if strings.HasPrefix(s, "c3 ") {
					t.Errorf("AfterTool saw %q, want none of the closing outputs", seen)
				}
			}
		})
	}
}

func TestAToolHookErrorFailsTheAnswer(t *testing.T) {
	boom := errors.New("boom")
	failing := func(at string, panics bool) func(protocol.FunctionCall) error {
		return func(fc protocol.FunctionCall) error {
			if fc.CallID != at {
				return nil
			}
			if panics {
				panic(boom)
			}
			return boom
		}
	}
	cases := map[string]struct {
		before, after bool
		panics        bool
		point         string
		ran           []string
		want          []string
	}{
		"BeforeTool's error": {before: true, point: "hook 1's BeforeTool", ran: []string{"c1"}, want: []string{"c1 found", "c2 " + failedNever, "c3 " + failedNever}},
		"AfterTool's error":  {after: true, point: "hook 1's AfterTool", ran: []string{"c1", "c2"}, want: []string{"c1 found", "c2 " + failedStart, "c3 " + failedNever}},
		"BeforeTool's panic": {before: true, panics: true, ran: []string{"c1"}, want: []string{"c1 found", "c2 " + failedNever, "c3 " + failedNever}},
		"AfterTool's panic":  {after: true, panics: true, ran: []string{"c1", "c2"}, want: []string{"c1 found", "c2 " + failedStart, "c3 " + failedNever}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}, call{"c2", "lookup", `{}`}, call{"c3", "lookup", `{}`}), textReply(t, "never"))
			s, _, in := watching(t, user("hi"))
			fail := failing("c2", c.panics)
			var hooks hook.Hooks
			if c.before {
				hooks.BeforeTool = func(_ context.Context, fc protocol.FunctionCall, _ *string) error { return fail(fc) }
			}
			if c.after {
				hooks.AfterTool = func(_ context.Context, fc protocol.FunctionCall, _ *protocol.FunctionCallOutput) error {
					return fail(fc)
				}
			}
			var ran []string
			look := lookup(nil)
			look.Run = func(_ context.Context, made tool.Call) (tool.Result, error) {
				ran = append(ran, made.ID)
				return tool.Text("found"), nil
			}
			r, raised := raising(t, agent.Agent{
				Hooks:  []hook.Hooks{{}, hooks},
				Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(look),
			}.Run(t.Context(), in))
			if c.panics {
				if raised != boom || r.err != nil {
					t.Errorf("raised %v, error %v, want the hook's panic", raised, r.err)
				}
			} else if raised != nil || !errors.Is(r.err, boom) || !strings.Contains(r.err.Error(), c.point) || !strings.Contains(r.err.Error(), "tool lookup") {
				t.Errorf("raised %v, error %v, want boom wrapped with %q and the tool's name", raised, r.err, c.point)
			}
			if !slices.Equal(ran, c.ran) || len(reqs()) != 1 {
				t.Errorf("ran %q after %d model calls, want %q after one", ran, len(reqs()), c.ran)
			}
			checkOneAnswer(t, s, in, 1, session.Failed)
			if got := storedOutputs(open(t, s, in.Session.ID())); !slices.Equal(got, c.want) {
				t.Errorf("the session holds %q, want %q", got, c.want)
			}
			if len(r.results) != 1 || r.results[0].CallID != "c1" {
				t.Errorf("results %+v, want c1's alone", r.results)
			}
		})
	}
}

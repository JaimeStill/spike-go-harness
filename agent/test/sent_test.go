package agent_test

import (
	"context"
	"errors"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func TestAnUninterruptedTurnIsSentInItsOrder(t *testing.T) {
	first := reply(t, "tool_calls", "Working.",
		call{"c1", "lookup", `{"q":"a"}`},
		call{"c2", "missing", `{}`},
		call{"c3", "lookup", `{"q":`},
		call{"c4", "lookup", `["x"]`},
		call{"c1", "lookup", `{"q":"b"}`},
		call{"c5", "fetch", `{}`},
		call{"c6", "breaks", ``},
		call{"c7", "parts", `{}`},
	)
	client, reqs := serve(t, first, toolReply(t, call{"c1", "lookup", `{"q":"c"}`}), textReply(t, "Done."))
	in := hi(t)
	in.Input = []protocol.Item{user("input")}
	before := func(_ context.Context, call int) ([]protocol.Item, error) {
		if call == 2 {
			return []protocol.Item{user("queued")}, nil
		}
		return nil, nil
	}
	look := lookup(nil)
	look.Run = func(_ context.Context, c tool.Call) (tool.Result, error) {
		return tool.Text("found " + string(c.Arguments)), nil
	}
	answered(t, agent.Agent{
		Hooks:  beforeModel(before),
		Client: client, Model: "agent", MaxCalls: 3,
		Trusted: sources(look, fetch(new([]string), tool.Facts{}),
			tool.Tool{Name: "breaks", Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, errors.New("broken") }},
			tool.Tool{Name: "parts", Run: func(context.Context, tool.Call) (tool.Result, error) {
				return tool.Result{Parts: textParts("one", "", "two")}, nil
			}},
		),
		Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
			if c.Tool == "fetch" {
				return policy.Deny, nil
			}
			return policy.Allow, nil
		}),
	}.Run(t.Context(), in))
	const (
		opening = `{"role":"user","content":"hi"},{"role":"user","content":"input"}`
		turn    = `{"role":"assistant","content":"Working.","tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"a\"}"}},
			{"id":"c2","type":"function","function":{"name":"missing","arguments":"{}"}},
			{"id":"c3","type":"function","function":{"name":"lookup","arguments":"{\"invalid_arguments\":\"{\\\"q\\\":\"}"}},
			{"id":"c4","type":"function","function":{"name":"lookup","arguments":"{\"invalid_arguments\":[\"x\"]}"}},
			{"id":"c1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"b\"}"}},
			{"id":"c5","type":"function","function":{"name":"fetch","arguments":"{}"}},
			{"id":"c6","type":"function","function":{"name":"breaks","arguments":"{}"}},
			{"id":"c7","type":"function","function":{"name":"parts","arguments":"{}"}}]},
			{"role":"tool","content":"found {\"q\":\"a\"}","tool_call_id":"c1"},
			{"role":"tool","content":"{\"error\":\"unknown tool \\\"missing\\\"; the tools are breaks, fetch, lookup, parts\"}","tool_call_id":"c2"},
			{"role":"tool","content":"{\"error\":\"malformed arguments for tool lookup: not a JSON object\"}","tool_call_id":"c3"},
			{"role":"tool","content":"{\"error\":\"malformed arguments for tool lookup: not a JSON object\"}","tool_call_id":"c4"},
			{"role":"tool","content":"found {\"q\":\"b\"}","tool_call_id":"c1"},
			{"role":"tool","content":"{\"error\":\"the policy denies this call of tool fetch\"}","tool_call_id":"c5"},
			{"role":"tool","content":"{\"error\":\"broken\"}","tool_call_id":"c6"},
			{"role":"tool","content":"one\ntwo","tool_call_id":"c7"},
			{"role":"user","content":"queued"}`
		next = `{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"c\"}"}}]},
			{"role":"tool","content":"found {\"q\":\"c\"}","tool_call_id":"c1"}`
	)
	want := []string{`[` + opening + `]`, `[` + opening + `,` + turn + `]`, `[` + opening + `,` + turn + `,` + next + `]`}
	if len(reqs()) != len(want) {
		t.Fatalf("model calls = %d, want %d", len(reqs()), len(want))
	}
	for i, req := range reqs() {
		if got := string(members(t, req.Body)["messages"]); canonical(t, got) != canonical(t, want[i]) {
			t.Errorf("model call %d was sent %s, want %s", i+1, got, want[i])
		}
	}
}

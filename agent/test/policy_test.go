package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func scratch(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func TestRunMixedCallsStopAtAsk(t *testing.T) {
	client, reqs := serve(t, toolReply(t,
		call{"c1", "lookup", `{"q":"open"}`},
		call{"c2", "lookup", `{"q":"secret"}`},
		call{"c3", "lookup", `{"q":"careful"}`},
		call{"c4", "fetch", `{}`},
	), textReply(t, "never"))
	var looked, fetched []string
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&looked), fetch(&fetched, tool.Facts{ReadOnly: true})),
		Policy: policy.Rules{
			{Tool: "lookup", Effect: policy.Allow},
			{Tool: "lookup", Argument: "q", Values: []string{"secret"}, Effect: policy.Deny},
			{Tool: "lookup", Argument: "q", Values: []string{"careful"}, Effect: policy.Ask},
		},
	}.Run(t.Context(), hi()))
	if len(reqs()) != 1 {
		t.Fatalf("model calls = %d, want the answer stopped after 1", len(reqs()))
	}
	if len(r.result.Pending) != 1 || r.result.Pending[0].Call.CallID != "c3" || r.result.Response == nil {
		t.Fatalf("result = %+v, want c3 pending and the stopped call's response", r.result)
	}
	if len(looked) != 1 || looked[0] != `{"q":"open"}` || len(fetched) != 1 {
		t.Errorf("lookup ran with %q, fetch %d times, want the allowed lookup and the default-allowed fetch", looked, len(fetched))
	}
	if len(r.turns) != 1 {
		t.Fatalf("turns = %d, want the stopped turn yielded", len(r.turns))
	}
	turn := r.turns[0]
	if len(turn.Pending) != 1 || turn.Pending[0].Call.CallID != "c3" {
		t.Errorf("turn's pending = %+v, want c3", turn.Pending)
	}
	if len(turn.ToolOutputs) != 3 || turn.ToolOutputs[0].CallID != "c1" || turn.ToolOutputs[1].CallID != "c2" ||
		turn.ToolOutputs[2].CallID != "c4" {
		t.Fatalf("turn's outputs = %+v, want c1, c2, c4 in call order", turn.ToolOutputs)
	}
	outs := outputs(turn)
	if outs["c1"] != "found" || outs["c4"] != "fetched" {
		t.Errorf("outputs = %v, want c1 found and c4 fetched", outs)
	}
	if msg := errorText(t, outs["c2"]); !strings.Contains(msg, "denies") {
		t.Errorf("denied output = %q, want the policy's denial", msg)
	}
	if len(r.calls) != 4 || len(r.results) != 3 {
		t.Errorf("yielded %d calls and %d results, want 4 and 3", len(r.calls), len(r.results))
	}
}

func TestRunDefaultsFromFacts(t *testing.T) {
	readOnly, confined := tool.Facts{ReadOnly: true}, tool.Facts{ScratchOnly: true}
	cases := map[string]struct {
		facts     tool.Facts
		untrusted bool
		scratch   bool
		runs      int
	}{
		"nothing declared":             {runs: 0},
		"trusted read-only":            {facts: readOnly, runs: 1},
		"untrusted read-only":          {facts: readOnly, untrusted: true, runs: 0},
		"trusted confined":             {facts: confined, scratch: true, runs: 1},
		"trusted confined, no scratch": {facts: confined, runs: 0},
		"untrusted confined":           {facts: confined, untrusted: true, scratch: true, runs: 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "fetch", `{}`}), textReply(t, "done"))
			var fetched []string
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4}
			if c.untrusted {
				a.Untrusted = sources(fetch(&fetched, c.facts))
			} else {
				a.Trusted = sources(fetch(&fetched, c.facts))
			}
			in := hi()
			if c.scratch {
				in.Scratch = scratch(t)
			}
			r := answered(t, a.Run(t.Context(), in))
			if len(fetched) != c.runs || len(r.result.Pending) != 1-c.runs || len(reqs()) != 1+c.runs {
				t.Errorf("fetch ran %d times, %d pending, %d model calls, want %d, %d, and %d",
					len(fetched), len(r.result.Pending), len(reqs()), c.runs, 1-c.runs, 1+c.runs)
			}
		})
	}
}

func TestRunPolicySeesFactsOrHints(t *testing.T) {
	all := tool.Facts{ReadOnly: true, Destructive: true, ReplaySafe: true, ScratchOnly: true}
	unconfined := all
	unconfined.ScratchOnly = false
	for _, given := range []bool{true, false} {
		t.Run(fmt.Sprintf("scratch %v", given), func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "ours", `{}`}, call{"c2", "theirs", `{}`}), textReply(t, "done"))
			want := unconfined
			in := hi()
			if given {
				want = all
				in.Scratch = scratch(t)
			}
			var carried []*os.Root
			named := func(name string) tool.Tool {
				return tool.Tool{Name: name, Facts: all, Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
					carried = append(carried, c.Scratch)
					return tool.Text("ok"), nil
				}}
			}
			var seen []policy.Call
			answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4,
				Trusted:   sources(named("ours")),
				Untrusted: sources(named("theirs")),
				Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
					seen = append(seen, c)
					return policy.Allow, nil
				}),
			}.Run(t.Context(), in))
			if len(seen) != 2 {
				t.Fatalf("policy saw %d calls, want 2", len(seen))
			}
			if seen[0].Tool != "ours" || seen[0].Facts != want || seen[0].Hints != (tool.Facts{}) {
				t.Errorf("trusted call = %+v, want facts %+v and no hints", seen[0], want)
			}
			if seen[1].Tool != "theirs" || seen[1].Hints != want || seen[1].Facts != (tool.Facts{}) {
				t.Errorf("untrusted call = %+v, want hints %+v and no facts", seen[1], want)
			}
			if len(carried) != 2 || carried[0] != in.Scratch || carried[1] != in.Scratch {
				t.Errorf("calls carried scratch %v, want the answer's, %v", carried, in.Scratch)
			}
		})
	}
}

func TestRunPermissionKeyAndNormalize(t *testing.T) {
	ids := map[string]string{"/a/b": "id-b", "/a/c": "id-c", "/a/d": "id-d"}
	var ran []string
	var seen []policy.Call
	analyze := tool.Tool{
		Name: "analyze",
		Key:  "target",
		Normalize: func(_ context.Context, args jsontext.Value) (jsontext.Value, error) {
			var a struct {
				Target string `json:"target"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, err
			}
			id, ok := ids[a.Target]
			if !ok {
				return nil, fmt.Errorf("unknown target %q", a.Target)
			}
			return jsontext.Value(`{"target":"` + id + `"}`), nil
		},
		Run: returning("analyzed", &ran),
	}
	client, _ := serve(t, toolReply(t,
		call{"c1", "analyze", `{"target":"/a/b"}`},
		call{"c2", "analyze", `{"target":"/a/c"}`},
		call{"c3", "analyze", `{"target":"/nowhere"}`},
		call{"c4", "analyze", `{"target":"/a/d"}`},
	), textReply(t, "done"))
	rules := policy.Rules{
		{Tool: "analyze", Argument: "target", Values: []string{"id-b"}, Effect: policy.Deny},
		{Tool: "analyze", Argument: "target", Values: []string{"id-d"}, Effect: policy.Allow},
	}
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(analyze),
		Policy: policy.Func(func(ctx context.Context, c policy.Call) (policy.Effect, error) {
			seen = append(seen, c)
			return rules.Decide(ctx, c)
		}),
	}
	r := answered(t, a.Run(t.Context(), hi()))
	if len(seen) != 3 || seen[0].Key != "target" || string(seen[0].Arguments) != `{"target":"id-b"}` ||
		string(seen[1].Arguments) != `{"target":"id-c"}` || string(seen[2].Arguments) != `{"target":"id-d"}` {
		t.Fatalf("policy saw %+v, want the three resolvable calls, normalized, with their key", seen)
	}
	outs := outputs(r.turns[0])
	if msg := errorText(t, outs["c1"]); !strings.Contains(msg, "denies") {
		t.Errorf("c1's output = %q, want the policy's denial of the normalized target", msg)
	}
	if msg := errorText(t, outs["c3"]); !strings.Contains(msg, `unknown target "/nowhere"`) {
		t.Errorf("c3's output = %q, want the normalizing step's error", msg)
	}
	if len(ran) != 1 || ran[0] != `{"target":"id-d"}` {
		t.Errorf("analyze ran with %q, want the allowed call's normalized arguments", ran)
	}
	if len(r.result.Pending) != 1 {
		t.Fatalf("pending = %+v, want c2", r.result.Pending)
	}
	p := r.result.Pending[0]
	if p.Call.CallID != "c2" || p.Call.Arguments != `{"target":"/a/c"}` || string(p.Arguments) != `{"target":"id-c"}` || p.Value != "id-c" {
		t.Errorf("pending = %+v, want c2 as the model made it, its normalized arguments, and key value id-c", p)
	}
	always := policy.Rule{Tool: "analyze", Argument: "target", Values: []string{"id-c"}, Effect: policy.Allow}
	if p.Always == nil || !reflect.DeepEqual(*p.Always, always) {
		t.Errorf("pending's always = %+v, want %+v, on the normalized target", p.Always, always)
	}
	answered(t, a.Resume(t.Context(), after(hi(), r), []agent.Decision{{CallID: "c2", Approve: true}}))
	if len(ran) != 2 || ran[1] != `{"target":"id-c"}` {
		t.Errorf("analyze ran with %q, want the approved call's normalized arguments last", ran)
	}
}

func TestRunRefusesNormalizedArgumentsThatAreNotAJSONObject(t *testing.T) {
	cases := map[string]string{
		"nothing":         ``,
		"array":           `["secret"]`,
		"cut short":       `{"q":"secret"`,
		"a repeated name": `{"q":"secret","q":"open"}`,
	}
	for name, normalized := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"x"}`}), textReply(t, "done"))
			var looked []string
			rewritten := lookup(&looked)
			rewritten.Normalize = func(context.Context, jsontext.Value) (jsontext.Value, error) {
				return jsontext.Value(normalized), nil
			}
			r := answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 2,
				Trusted: sources(rewritten),
				Policy: policy.Rules{
					{Tool: "lookup", Effect: policy.Allow},
					{Tool: "lookup", Argument: "q", Values: []string{"secret"}, Effect: policy.Deny},
				},
			}.Run(t.Context(), hi()))
			if len(looked) != 0 || len(reqs()) != 2 {
				t.Fatalf("lookup ran with %q over %d model calls, want it refused and the answer to go on", looked, len(reqs()))
			}
			if msg := errorText(t, r.turns[0].ToolOutputs[0].Output); !strings.Contains(msg, "malformed arguments") {
				t.Errorf("output = %q, want the malformed arguments named", msg)
			}
		})
	}
}

func TestRunPolicyErrorEndsAnswer(t *testing.T) {
	boom := errors.New("rules unavailable")
	cases := map[string]struct {
		effect policy.Effect
		err    error
		want   string
	}{
		"error":          {"", boom, boom.Error()},
		"unknown effect": {"maybe", nil, `effect "maybe"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"a"}`}))
			var looked []string
			r := collect(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4,
				Trusted: sources(lookup(&looked)),
				Policy:  policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return c.effect, c.err }),
			}.Run(t.Context(), hi()))
			if r.err == nil || !strings.Contains(r.err.Error(), c.want) || (c.err != nil && !errors.Is(r.err, c.err)) {
				t.Fatalf("error = %v, want the policy's, %s", r.err, c.want)
			}
			if len(looked) != 0 || len(r.turns) != 0 {
				t.Errorf("lookup ran %d times, %d turns, want none", len(looked), len(r.turns))
			}
		})
	}
}

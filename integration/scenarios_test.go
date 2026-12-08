//go:build integration

package integration_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	finalTool = "respond"

	maxCalls = 3
)

func reading(name, description, argument, result string) tool.Tool {
	return tool.Tool{
		Name:        name,
		Description: description,
		Parameters: jsontext.Value(fmt.Sprintf(
			`{"type":"object","properties":{%q:{"type":"string"}},"required":[%q],"additionalProperties":false}`, argument, argument)),
		Facts: tool.Facts{ReadOnly: true},
		Run: func(context.Context, tool.Call) (tool.Result, error) {
			return tool.Text(result), nil
		},
	}
}

var (
	weather = reading("get_weather", "Returns a city's current weather.", "city", `{"temp_c":-4,"conditions":"snow showers"}`)
	alerts  = reading("get_alerts", "Lists a city's weather alerts, one to a line. It returns nothing when there are none.", "city", "")
	respond = reading(finalTool, "Gives the user the final answer. Call it once you have what you need.", "answer", "delivered")
)

func trusted(tools ...tool.Tool) []tool.Source {
	return []tool.Source{tool.List(tools)}
}

func calls(turn agent.Turn) []protocol.FunctionCall {
	var out []protocol.FunctionCall
	for _, item := range turn.Output {
		if fc, ok := item.(protocol.FunctionCall); ok {
			out = append(out, fc)
		}
	}
	return out
}

func wantForced(tr *trial, o outcome) {
	tr.Helper()
	for i, s := range o.sent {
		if s.choice != string(protocol.ToolChoiceRequired) {
			tr.Errorf("request %d's tool choice is %q, want required", i+1, s.choice)
		}
	}
	for _, turn := range o.turns {
		if len(calls(turn)) == 0 {
			tr.Errorf("model call %d's reply calls no tool, though its request required one", turn.Call)
		}
	}
	if o.err == nil && (o.result.Final == nil || o.result.Final.Call.Name != finalTool) {
		tr.Errorf("the answer ended with %+v, want a call of %s", o.result, finalTool)
	}
}

func TestForcedAnswer(t *testing.T) {
	play(t, "forced-answer", runs, onAgent(frontierResponses, frontierCompletions), func(tr *trial) {
		o := tr.answer(agent.Agent{Trusted: trusted(weather, respond), FinalTool: finalTool, MaxCalls: maxCalls},
			"What is the weather in Bergen right now? Look it up with get_weather first, then give me the answer with respond.")
		wantForced(tr, o)
		tr.allow(o, agent.ErrMaxCalls, agent.ErrMaxOutputTokens)
		looked := false
		for _, turn := range o.turns[:max(len(o.turns)-1, 0)] {
			for _, fc := range calls(turn) {
				looked = looked || fc.Name == weather.Name
			}
		}
		tr.count("called get_weather in a reply before respond", o.result.Final != nil && looked)
	})
}

func TestReasoningSentBack(t *testing.T) {
	play(t, "reasoning", runs, onAgent(frontierResponses), func(tr *trial) {
		o := tr.answer(agent.Agent{
			Trusted:   trusted(weather),
			Reasoning: protocol.ReasoningParam{Effort: protocol.ReasoningEffortMedium},
			MaxCalls:  maxCalls,
		}, "I land tomorrow in one of Bergen, Oslo, or Tromso: whichever of the three is furthest north. Check its weather with get_weather, then tell me what to wear.")
		for i, s := range o.sent {
			if s.effort != string(protocol.ReasoningEffortMedium) || s.choice != "" {
				tr.Errorf("request %d has effort %q and tool choice %q, want medium and none", i+1, s.effort, s.choice)
			}
		}
		tr.allow(o, agent.ErrMaxCalls, agent.ErrMaxOutputTokens)
		returned, back := false, false
		for i, turn := range o.turns {
			for callID, reasoning := range leadingReasoning(turn) {
				returned = true
				if i+1 < len(o.sent) {
					wantReasoning(tr, o.sent[i], o.sent[i+1], reasoning, callID)
					back = true
				}
			}
		}
		tr.count("returned reasoning with a call", returned)
		tr.count("had it sent back", back)
		tr.count("ended in text", o.err == nil)
	})
}

func leadingReasoning(turn agent.Turn) map[string][]protocol.Reasoning {
	led := map[string][]protocol.Reasoning{}
	var reasoning []protocol.Reasoning
	open := false
	for _, item := range turn.Output {
		r, ok := item.(protocol.Reasoning)
		if ok {
			if !open {
				reasoning = nil
			}
			reasoning = append(reasoning, r)
		}
		open = ok
		if fc, ok := item.(protocol.FunctionCall); ok && len(reasoning) > 0 {
			led[fc.CallID] = reasoning
		}
	}
	return led
}

func wantReasoning(tr *trial, asked, next sent, reasoning []protocol.Reasoning, callID string) {
	tr.Helper()
	got, ok := next.calls[callID]
	if !ok {
		tr.Errorf("the next request has no call %s", callID)
		return
	}
	if tr.target.alias == live.Frontier {
		encrypted, err := returnedEncrypted(asked.reply)
		if err != nil {
			tr.Fatalf("read the reply: %v", err)
		}
		if len(got.encrypted) != len(reasoning) {
			tr.Errorf("call %s was sent back with %d encrypted reasoning items, want the reply's %d", callID, len(got.encrypted), len(reasoning))
		}
		for _, e := range got.encrypted {
			if !encrypted[e] {
				tr.Errorf("call %s was sent back with %d bytes of encrypted reasoning the reply doesn't hold", callID, len(e))
			}
		}
		return
	}
	var want strings.Builder
	for _, r := range reasoning {
		for _, p := range r.Content {
			want.WriteString(p.Text)
		}
	}
	if got.text != want.String() || got.text == "" {
		tr.Errorf("call %s was sent back with reasoning %q, want the reply's, %q", callID, got.text, want.String())
	}
}

func TestOutputLimit(t *testing.T) {
	play(t, "output-limit", runs, onAgent(frontierResponses), func(tr *trial) {
		o := tr.answer(agent.Agent{MaxOutputTokens: 16, MaxCalls: 1}, "Write three paragraphs about a lighthouse keeper.")
		if !errors.Is(o.err, agent.ErrMaxOutputTokens) {
			tr.Errorf("the answer ended with %v, want ErrMaxOutputTokens", o.err)
		}
	})
}

func TestParallelCallsOn(t *testing.T) {
	playParallel(t, "parallel-on", true)
}

func TestParallelCallsOff(t *testing.T) {
	playParallel(t, "parallel-off", false)
}

func playParallel(t *testing.T, scenario string, parallel bool) {
	t.Helper()
	play(t, scenario, runs, onAgent(frontierCompletions), func(tr *trial) {
		o := tr.answer(agent.Agent{
			Trusted:           trusted(weather, respond),
			FinalTool:         finalTool,
			ParallelToolCalls: &parallel,
			MaxCalls:          1,
		}, "What is the weather in Paris and in Tokyo right now? Look up both cities at once with get_weather, then give me the answer with respond.")
		wantForced(tr, o)
		if got := o.sent[0].parallel; got == nil || *got != parallel {
			tr.Errorf("the request doesn't set parallel tool calls to %t", parallel)
		}
		tr.allow(o, agent.ErrMaxCalls, agent.ErrMaxOutputTokens)
		several := false
		for _, turn := range o.turns {
			made := calls(turn)
			if len(turn.ToolOutputs) != len(made) {
				tr.Errorf("%d of the reply's %d calls have an output, want each", len(turn.ToolOutputs), len(made))
			}
			several = several || len(made) > 1
		}
		tr.count("made several calls in one reply", several)
	})
}

func TestEmptyResult(t *testing.T) {
	play(t, "empty-result", runs, onAgent(), func(tr *trial) {
		o := tr.answer(agent.Agent{Trusted: trusted(alerts), MaxCalls: maxCalls},
			"Are there any weather alerts for Bergen? Check with get_alerts, then tell me in one sentence.")
		tr.allow(o, agent.ErrMaxCalls, agent.ErrMaxOutputTokens)
		sentEmpty := false
		for i, turn := range o.turns {
			if i+1 == len(o.sent) {
				break
			}
			for _, fc := range calls(turn) {
				if fc.Name != alerts.Name {
					continue
				}
				if got := o.sent[i+1].outputs[fc.CallID]; got != `""` {
					tr.Errorf("call %s's empty result was sent as %s, want an empty string", fc.CallID, got)
				}
				sentEmpty = true
			}
		}
		tr.count("took an empty result", sentEmpty)
		tr.count("ended in text", o.err == nil)
	})
}

func TestLongPrompt(t *testing.T) {
	const lines, least, most, mostCached = 6000, 50_000, 70_000, 1000
	play(t, "long-prompt", 1, []target{agentCompletions}, func(tr *trial) {
		prompt := fmt.Sprintf("Note %d.\n", time.Now().UnixNano()) +
			strings.Repeat("The quick brown fox jumps over the lazy dog.\n", lines) +
			"Reply with the one word: done."
		o := tr.answer(agent.Agent{MaxCalls: 1}, prompt)
		tr.allow(o)
		usage := o.turns[0].Usage
		if usage.InputTokens < least || usage.InputTokens > most || usage.InputTokensDetails.CachedTokens > mostCached {
			tr.Errorf("the prompt took %d tokens, %d of them cached, want %d to %d and at most %d cached; change its lines, then run it again",
				usage.InputTokens, usage.InputTokensDetails.CachedTokens, least, most, mostCached)
		}
		records, err := requests.Records()
		if err != nil {
			tr.Fatal(err)
		}
		last := records[len(records)-1]
		tr.Logf("%d input tokens: headers after %d ms, then a longest silence of %d ms", usage.InputTokens, last.HeadersMS, last.SilenceMS)
	})
}

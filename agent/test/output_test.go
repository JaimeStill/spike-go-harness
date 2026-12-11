package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func textParts(texts ...string) []protocol.ContentPart {
	var parts []protocol.ContentPart
	for _, s := range texts {
		parts = append(parts, protocol.InputText{Text: s})
	}
	return parts
}

func lookedUp(out protocol.FunctionCallOutput) []protocol.Item {
	return []protocol.Item{protocol.FunctionCall{CallID: out.CallID, Name: "lookup", Arguments: `{}`}, out}
}

func sentOutputs(t *testing.T, req aitest.Request) []jsontext.Value {
	t.Helper()
	var body struct {
		Input []struct {
			Type   string         `json:"type"`
			Output jsontext.Value `json:"output"`
		} `json:"input"`
		Messages []wireMessage `json:"messages"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	var sent []jsontext.Value
	for _, item := range body.Input {
		if item.Type == "function_call_output" {
			sent = append(sent, item.Output)
		}
	}
	for _, m := range body.Messages {
		if m.Role == "tool" {
			sent = append(sent, m.Content)
			continue
		}
		if m.Content.Kind() != jsontext.KindBeginArray {
			continue
		}
		var blocks []struct {
			Type    string         `json:"type"`
			Content jsontext.Value `json:"content"`
		}
		if err := json.Unmarshal(m.Content, &blocks); err != nil {
			t.Fatal(err)
		}
		for _, b := range blocks {
			if b.Type == "tool_result" {
				sent = append(sent, b.Content)
			}
		}
	}
	return sent
}

func checkSentOutput(t *testing.T, reqs []aitest.Request, want string) {
	t.Helper()
	for i, req := range reqs {
		sent := sentOutputs(t, req)
		if len(sent) != 1 {
			t.Fatalf("request %d of those with the output sends outputs %s, want one", i+1, sent)
		}
		var got string
		if err := json.Unmarshal(sent[0], &got); err != nil || got != want {
			t.Errorf("request %d of those with the output sends %s, want the string %q", i+1, sent[0], want)
		}
	}
}

func TestAnOutputOfTextPartsIsSentAsOneString(t *testing.T) {
	formats := map[string]struct {
		over       connect
		look, text aitest.RawReply
	}{
		"completions": {overCompletions, chatFrames("tool_calls", chatCall), chatFrames("stop", chatText)},
		"responses": {overResponses(responses.Options{}),
			responsesFrames("completed", "null", responsesCall), responsesFrames("completed", "null", responsesText)},
		"messages": {overMessages, messagesFrames("tool_use", messagesCall), messagesFrames("end_turn", messagesText)},
	}
	results := map[string]struct {
		parts, kept []protocol.ContentPart
		want        string
	}{
		"one part":         {textParts(" {\"temp_c\":-4}\n\n<é> "), textParts(" {\"temp_c\":-4}\n\n<é> "), " {\"temp_c\":-4}\n\n<é> "},
		"several parts":    {textParts("one\n", " two", "three"), textParts("one\n", " two", "three"), "one\n\n two\nthree"},
		"some empty parts": {textParts("", "one", "", "two", ""), textParts("one", "two"), "one\ntwo"},
		"only empty parts": {textParts("", ""), nil, ""},
		"no parts":         {nil, nil, ""},
	}
	for format, f := range formats {
		for name, c := range results {
			start := func(t *testing.T, replies ...aitest.Reply) (agent.Agent, func() []aitest.Request) {
				t.Helper()
				client, reqs := serveOver(t, f.over, replies...)
				look := tool.Tool{Name: "lookup", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
					return tool.Result{Parts: c.parts}, nil
				}}
				return agent.Agent{Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 2, MaxOutputTokens: 64, Trusted: sources(look)}, reqs
			}
			checkKept := func(t *testing.T, r record) {
				t.Helper()
				want := []protocol.FunctionCallOutput{{CallID: "c1", OutputParts: c.kept}}
				if !reflect.DeepEqual(r.results, want) || !reflect.DeepEqual(r.turns[0].ToolOutputs, want) {
					t.Errorf("yielded %+v, turn holds %+v, want the parts in both, %+v", r.results, r.turns[0].ToolOutputs, want)
				}
			}
			checkRequests := func(t *testing.T, reqs []aitest.Request, n int) {
				t.Helper()
				if len(reqs) != n {
					t.Fatalf("requests = %d, want %d", len(reqs), n)
				}
			}
			t.Run(format+" "+name+" from a tool, and on each repeat", func(t *testing.T) {
				a, reqs := start(t, f.look, dropped(f.text, 1), unparsed(500, "peg-native"), f.text)
				r := answered(t, a.Run(t.Context(), hi(t)))
				checkRequests(t, reqs(), 4)
				checkSentOutput(t, reqs()[1:], c.want)
				checkKept(t, r)
			})
			t.Run(format+" "+name+" after a resume", func(t *testing.T) {
				a, reqs := start(t, f.look, f.text)
				a.Policy = policy.Rules{{Tool: "lookup", Effect: policy.Ask}}
				in := hi(t)
				answered(t, a.Run(t.Context(), in))
				r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
				checkRequests(t, reqs(), 2)
				checkSentOutput(t, reqs()[1:], c.want)
				checkKept(t, r)
			})
			t.Run(format+" "+name+" in the host's items", func(t *testing.T) {
				a, reqs := start(t, f.text)
				host := func() []protocol.Item {
					return lookedUp(protocol.FunctionCallOutput{CallID: "c1", OutputParts: slices.Clone(c.parts)})
				}
				in := hi(t)
				in.Input = host()
				answered(t, a.Run(t.Context(), in))
				checkRequests(t, reqs(), 1)
				checkSentOutput(t, reqs(), c.want)
				if !reflect.DeepEqual(in.Input, host()) {
					t.Errorf("the host's items = %+v, want them unchanged, %+v", in.Input, host())
				}
				if stored := in.Session.Items()[1:3]; !reflect.DeepEqual(stored, host()) {
					t.Errorf("the session's items = %+v, want the host's parts kept, %+v", stored, host())
				}
			})
			t.Run(format+" "+name+" in the session's history", func(t *testing.T) {
				a, reqs := start(t, f.text)
				history := lookedUp(protocol.FunctionCallOutput{CallID: "c1", OutputParts: c.parts})
				answered(t, a.Run(t.Context(), holding(t, append([]protocol.Item{user("hi")}, history...)...)))
				checkRequests(t, reqs(), 1)
				checkSentOutput(t, reqs(), c.want)
			})
			t.Run(format+" "+name+" in the items a hook adds", func(t *testing.T) {
				a, reqs := start(t, f.text)
				added := lookedUp(protocol.FunctionCallOutput{CallID: "c1", OutputParts: c.parts})
				in := hi(t)
				a.Hooks = beforeModel(func(context.Context, int) ([]protocol.Item, error) { return added, nil })
				r := answered(t, a.Run(t.Context(), in))
				checkRequests(t, reqs(), 1)
				checkSentOutput(t, reqs(), c.want)
				if !reflect.DeepEqual(r.turns[0].Input, added) {
					t.Errorf("turn's input = %+v, want the items as added, %+v", r.turns[0].Input, added)
				}
			})
			t.Run(format+" "+name+" from the final tool", func(t *testing.T) {
				a, _ := start(t, f.look)
				a.FinalTool = "lookup"
				r := answered(t, a.Run(t.Context(), hi(t)))
				checkKept(t, r)
				if r.result.Final == nil || !reflect.DeepEqual(r.result.Final.Output, r.results[0]) {
					t.Errorf("final = %+v, want the yielded output, %+v", r.result.Final, r.results[0])
				}
			})
		}
	}
}

func TestAHostsOutputThatIsNotAllTextPartsIsRefused(t *testing.T) {
	cases := map[string]struct {
		output protocol.FunctionCallOutput
		want   string
	}{
		"audio after text": {protocol.FunctionCallOutput{OutputParts: append(textParts("one"), protocol.InputAudio{Data: []byte{1}, Format: protocol.AudioFormatWAV})},
			"part 1: unsupported part protocol.InputAudio"},
		"audio after an image": {protocol.FunctionCallOutput{OutputParts: []protocol.ContentPart{picture("image/png", "one"), clip("two")}},
			"part 0: unsupported part protocol.InputImage"},
		"a string and parts": {protocol.FunctionCallOutput{Output: "one", OutputParts: textParts("two")},
			"both Output and OutputParts"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			c.output.CallID = "c1"
			in := hi(t)
			in.Input = lookedUp(c.output)
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
			if r.err == nil || !strings.Contains(r.err.Error(), c.want) || len(reqs()) != 0 || len(withheldEvents(r)) != 0 {
				t.Errorf("error = %v after %d requests, want one naming %q, after none", r.err, len(reqs()), c.want)
			}
		})
	}
}

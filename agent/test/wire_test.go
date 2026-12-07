package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/format/messages"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type connect func(url string, hc *http.Client) (*ai.Client, error)

func overCompletions(url string, hc *http.Client) (*ai.Client, error) {
	return ai.New(url, hc, completions.New(completions.Options{}), ai.Options{})
}

func overResponses(opts responses.Options) connect {
	return func(url string, hc *http.Client) (*ai.Client, error) {
		return ai.New(url, hc, responses.New(opts), ai.Options{})
	}
}

func overMessages(url string, hc *http.Client) (*ai.Client, error) {
	return ai.New(url, hc, messages.New(messages.Options{}), ai.Options{})
}

func serveOver(t *testing.T, over connect, replies ...aitest.Reply) (*ai.Client, func() []aitest.Request) {
	t.Helper()
	raw := func(_ context.Context, req aitest.RawRequest) aitest.Reply {
		return replies[min(req.Arrival, len(replies))-1]
	}
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			return replies[min(req.Arrival, len(replies))-1]
		},
		Raw: map[string]func(context.Context, aitest.RawRequest) aitest.Reply{"responses": raw, "messages": raw},
	})
	client, err := over(e.URL(), &http.Client{Transport: &http.Transport{DisableKeepAlives: true}})
	if err != nil {
		t.Fatal(err)
	}
	return client, e.Requests
}

func frames(events ...string) aitest.RawReply {
	r := aitest.RawReply{Frames: []aitest.Frame{}}
	for _, e := range events {
		r.Frames = append(r.Frames, aitest.Frame{Data: e})
	}
	return r
}

func chatFrames(finish string, deltas ...string) aitest.RawReply {
	const head = `{"id":"chatcmpl-1","object":"chat.completion.chunk","model":"served-model","choices":[{"index":0,`
	var events []string
	for _, d := range deltas {
		events = append(events, head+`"delta":`+d+`,"finish_reason":null}]}`)
	}
	return frames(append(events, head+`"delta":{},"finish_reason":"`+finish+`"}]}`, "[DONE]")...)
}

type outputItem struct {
	added, done string
	deltas      []string
}

func responsesFrames(status, details string, items ...outputItem) aitest.RawReply {
	events := []string{`{"type":"response.created","response":{"id":"resp_1","object":"response","model":"served-model","status":"in_progress"}}`}
	var done []string
	for _, item := range items {
		events = append(events, `{"type":"response.output_item.added","item":`+item.added+`}`)
		events = append(events, item.deltas...)
		events = append(events, `{"type":"response.output_item.done","item":`+item.done+`}`)
		done = append(done, item.done)
	}
	return frames(append(events, fmt.Sprintf(
		`{"type":"response.%s","response":{"id":"resp_1","object":"response","model":"served-model","status":%q,"incomplete_details":%s,"output":[%s]}}`,
		status, status, details, strings.Join(done, ",")))...)
}

func messagesFrames(stop string, blocks ...[]string) aitest.RawReply {
	events := []string{`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"served-model","stop_reason":null,"usage":{"input_tokens":4,"output_tokens":1}}}`}
	for i, block := range blocks {
		events = append(events, fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, i, block[0]))
		for _, d := range block[1:] {
			events = append(events, fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":%s}`, i, d))
		}
		events = append(events, fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
	}
	return frames(append(events,
		`{"type":"message_delta","delta":{"stop_reason":"`+stop+`","stop_sequence":null},"usage":{"output_tokens":5}}`,
		`{"type":"message_stop"}`)...)
}

var (
	chatCall = `{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]}`
	chatText = `{"content":"Done."}`

	responsesCall = outputItem{
		added:  `{"type":"function_call","id":"fc_1","call_id":"c1","name":"lookup","arguments":"","status":"in_progress"}`,
		deltas: []string{`{"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"{\"q\":\"x\"}"}`},
		done:   `{"type":"function_call","id":"fc_1","call_id":"c1","name":"lookup","arguments":"{\"q\":\"x\"}","status":"completed"}`,
	}
	responsesText = outputItem{
		added: `{"type":"message","id":"msg_1","status":"in_progress","role":"assistant","content":[]}`,
		deltas: []string{
			`{"type":"response.content_part.added","item_id":"msg_1","part":{"type":"output_text","text":""}}`,
			`{"type":"response.output_text.delta","item_id":"msg_1","delta":"Done."}`,
		},
		done: `{"type":"message","id":"msg_1","status":"completed","role":"assistant","content":[{"type":"output_text","text":"Done."}]}`,
	}

	messagesCall = []string{`{"type":"tool_use","id":"c1","name":"lookup","input":{}}`, `{"type":"input_json_delta","partial_json":"{\"q\":\"x\"}"}`}
	messagesText = []string{`{"type":"text","text":""}`, `{"type":"text_delta","text":"Done."}`}
)

func members(t *testing.T, body []byte) map[string]jsontext.Value {
	t.Helper()
	var m map[string]jsontext.Value
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func elements(t *testing.T, req aitest.Request, member string) []jsontext.Value {
	t.Helper()
	var values []jsontext.Value
	if err := json.Unmarshal(members(t, req.Body)[member], &values); err != nil {
		t.Fatalf("request's %s: %v", member, err)
	}
	return values
}

func canonical(t *testing.T, v string) string {
	t.Helper()
	c := jsontext.Value(v)
	if err := c.Canonicalize(); err != nil {
		t.Fatalf("%s: %v", v, err)
	}
	return string(c)
}

func TestRunSendsTheControlsWithEveryModelCall(t *testing.T) {
	set := agent.Agent{
		Reasoning:         protocol.ReasoningParam{Effort: protocol.ReasoningEffortHigh, Summary: protocol.ReasoningSummaryDetailed},
		MaxOutputTokens:   2048,
		ParallelToolCalls: new(false),
	}
	chat := []aitest.Reply{chatFrames("tool_calls", chatCall), chatFrames("stop", chatText)}
	open := []aitest.Reply{responsesFrames("completed", "null", responsesCall), responsesFrames("completed", "null", responsesText)}
	anthropic := []aitest.Reply{messagesFrames("tool_use", messagesCall), messagesFrames("end_turn", messagesText)}
	cases := map[string]struct {
		over    connect
		replies []aitest.Reply
		agent   agent.Agent
		want    map[string]string
	}{
		"completions set": {overCompletions, chat, set, map[string]string{
			"reasoning_effort": `"high"`, "max_completion_tokens": `2048`, "parallel_tool_calls": `false`,
		}},
		"completions parallel": {overCompletions, chat, agent.Agent{ParallelToolCalls: new(true)}, map[string]string{
			"reasoning_effort": "", "max_completion_tokens": "", "parallel_tool_calls": `true`,
		}},
		"completions unset": {overCompletions, chat, agent.Agent{}, map[string]string{
			"reasoning_effort": "", "max_completion_tokens": "", "parallel_tool_calls": "",
		}},
		"responses set": {overResponses(responses.Options{}), open, set, map[string]string{
			"reasoning": `{"effort":"high","summary":"detailed"}`, "max_output_tokens": `2048`, "parallel_tool_calls": `false`,
		}},
		"responses unset": {overResponses(responses.Options{}), open, agent.Agent{}, map[string]string{
			"reasoning": "", "max_output_tokens": "", "parallel_tool_calls": "",
		}},
		"messages set": {overMessages, anthropic, set, map[string]string{
			"thinking": `{"type":"adaptive","display":"summarized"}`, "output_config": `{"effort":"high"}`,
			"max_tokens": `2048`, "tool_choice": `{"type":"auto","disable_parallel_tool_use":true}`,
		}},
		"messages with a limit alone": {overMessages, anthropic, agent.Agent{MaxOutputTokens: 64}, map[string]string{
			"thinking": "", "output_config": "", "max_tokens": `64`, "tool_choice": "",
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, c.over, c.replies...)
			var args []string
			a := c.agent
			a.Client, a.Model, a.MaxCalls, a.Trusted = client, "agent", 2, sources(lookup(&args))
			answered(t, a.Run(t.Context(), hi()))
			if len(reqs()) != 2 {
				t.Fatalf("model calls = %d, want 2", len(reqs()))
			}
			for i, req := range reqs() {
				sent := members(t, req.Body)
				for member, want := range c.want {
					got, ok := sent[member]
					switch {
					case want == "" && ok:
						t.Errorf("request %d sends %s %s, want none", i+1, member, got)
					case want != "" && !ok:
						t.Errorf("request %d sends no %s, want %s", i+1, member, want)
					case want != "" && canonical(t, string(got)) != canonical(t, want):
						t.Errorf("request %d's %s = %s, want %s", i+1, member, got, want)
					}
				}
			}
		})
	}
}

func TestRunResumeAndAwaitKeepTheControlsTheyWereGiven(t *testing.T) {
	methods := map[string]func(agent.Agent) iter.Seq2[agent.Event, error]{
		"Run": func(a agent.Agent) iter.Seq2[agent.Event, error] { return a.Run(t.Context(), hi()) },
		"Resume": func(a agent.Agent) iter.Seq2[agent.Event, error] {
			in := agent.Answer{Items: []protocol.Item{user("hi"), protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`}}}
			return a.Resume(t.Context(), in, []agent.Decision{{CallID: "c1"}})
		},
		"Await": func(a agent.Agent) iter.Seq2[agent.Event, error] {
			return a.Await(t.Context(), hi(), starting("child", func(context.Context) []protocol.Item {
				return []protocol.Item{user("result")}
			}))
		},
	}
	for method, start := range methods {
		t.Run(method, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			parallel := false
			seq := start(agent.Agent{Client: client, Model: "agent", MaxCalls: 1, ParallelToolCalls: &parallel})
			parallel = true
			answered(t, seq)
			if len(reqs()) != 1 {
				t.Fatalf("model calls = %d, want 1", len(reqs()))
			}
			if got := string(members(t, reqs()[0].Body)["parallel_tool_calls"]); got != "false" {
				t.Errorf("sent parallel_tool_calls = %q, want the false %s was given", got, method)
			}
		})
	}
}

func TestReasoningGoesBackWithTheCallsItLedTo(t *testing.T) {
	encrypted := outputItem{
		added: `{"type":"reasoning","id":"rs_1","summary":[],"status":"in_progress"}`,
		done:  `{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Look it up."}],"encrypted_content":"b3BhcXVl+/==","status":"completed"}`,
	}
	plain := outputItem{
		added: `{"type":"reasoning","id":"rs_1","summary":[],"content":[],"encrypted_content":"","status":"in_progress"}`,
		deltas: []string{
			`{"type":"response.reasoning_text.delta","item_id":"rs_1","delta":"I need\n"}`,
			`{"type":"response.reasoning_text.delta","item_id":"rs_1","delta":" the <tool>. "}`,
		},
		done: `{"type":"reasoning","id":"rs_1","summary":[],"content":[{"type":"reasoning_text","text":"I need\n the <tool>. "}],"encrypted_content":""}`,
	}
	thinking := []string{
		`{"type":"thinking","thinking":"","signature":""}`,
		`{"type":"thinking_delta","thinking":"I need\n"}`,
		`{"type":"thinking_delta","thinking":" the <tool>. "}`,
		`{"type":"signature_delta","signature":"c2lnbmVk+/=="}`,
	}
	redacted := []string{`{"type":"redacted_thinking","data":"aGlkZGVu+/=="}`}
	sentCall := `{"type":"function_call","id":"fc_1","call_id":"c1","name":"lookup","arguments":"{\"q\":\"x\"}"}`
	sentOutput := `{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"found"}]}`
	cases := map[string]struct {
		over        connect
		first, last aitest.Reply
		member      string
		want        []string
	}{
		"completions": {
			overCompletions,
			chatFrames("tool_calls", `{"reasoning_content":"I need\n"}`, `{"reasoning_content":" the <tool>. "}`, chatCall),
			chatFrames("stop", chatText),
			"messages",
			[]string{
				`{"role":"assistant","reasoning_content":"I need\n the <tool>. ","tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]}`,
				`{"role":"tool","tool_call_id":"c1","content":"found"}`,
			},
		},
		"responses encrypted": {
			overResponses(responses.Options{}),
			responsesFrames("completed", "null", encrypted, responsesCall),
			responsesFrames("completed", "null", responsesText),
			"input",
			[]string{
				`{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Look it up."}],"encrypted_content":"b3BhcXVl+/=="}`,
				sentCall, sentOutput,
			},
		},
		"responses text": {
			overResponses(responses.Options{ResendReasoningText: true}),
			responsesFrames("completed", "null", plain, responsesCall),
			responsesFrames("completed", "null", responsesText),
			"input",
			[]string{
				`{"type":"reasoning","id":"rs_1","summary":[],"content":[{"type":"reasoning_text","text":"I need\n the <tool>. "}]}`,
				sentCall, sentOutput,
			},
		},
		"messages": {
			overMessages,
			messagesFrames("tool_use", thinking, redacted, messagesCall),
			messagesFrames("end_turn", messagesText),
			"messages",
			[]string{
				`{"role":"assistant","content":[
					{"type":"thinking","thinking":"I need\n the <tool>. ","signature":"c2lnbmVk+/=="},
					{"type":"redacted_thinking","data":"aGlkZGVu+/=="},
					{"type":"tool_use","id":"c1","name":"lookup","input":{"q":"x"}}]}`,
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":[{"type":"text","text":"found"}]}]}`,
			},
		},
	}
	for name, c := range cases {
		check := func(t *testing.T, reqs []aitest.Request) {
			t.Helper()
			if len(reqs) != 2 {
				t.Fatalf("model calls = %d, want 2", len(reqs))
			}
			sent := elements(t, reqs[1], c.member)
			if len(sent) != len(c.want)+1 {
				t.Fatalf("second request's %s = %s, want the user's message and %d more", c.member, sent, len(c.want))
			}
			for i, want := range c.want {
				if got := canonical(t, string(sent[i+1])); got != canonical(t, want) {
					t.Errorf("second request's %s[%d] = %s, want %s", c.member, i+1, got, canonical(t, want))
				}
			}
		}
		var args []string
		a := agent.Agent{Model: "agent", MaxCalls: 2, MaxOutputTokens: 64, Trusted: sources(lookup(&args))}
		t.Run(name+" in one answer", func(t *testing.T) {
			a := a
			var reqs func() []aitest.Request
			a.Client, reqs = serveOver(t, c.over, c.first, c.last)
			answered(t, a.Run(t.Context(), hi()))
			check(t, reqs())
		})
		t.Run(name+" across a resume", func(t *testing.T) {
			a := a
			var reqs func() []aitest.Request
			a.Client, reqs = serveOver(t, c.over, c.first, c.last)
			a.Policy = policy.Rules{{Tool: "lookup", Effect: policy.Ask}}
			stopped := answered(t, a.Run(t.Context(), hi()))
			answered(t, a.Resume(t.Context(), after(hi(), stopped), []agent.Decision{{CallID: "c1", Approve: true}}))
			check(t, reqs())
		})
	}
}

func TestRunEndsAtAnIncompleteResponse(t *testing.T) {
	cases := map[string]struct {
		over  connect
		reply aitest.Reply
		limit bool
		want  string
	}{
		"completions length":         {overCompletions, chatFrames("length", chatText), true, "max_output_tokens"},
		"completions content filter": {overCompletions, chatFrames("content_filter", chatText), false, "content_filter"},
		"responses max_output_tokens": {overResponses(responses.Options{}),
			responsesFrames("incomplete", `{"reason":"max_output_tokens"}`, responsesText), true, "max_output_tokens"},
		"responses max_tokens": {overResponses(responses.Options{}),
			responsesFrames("incomplete", `{"reason":"max_tokens"}`, responsesText), true, "max_tokens"},
		"responses content filter": {overResponses(responses.Options{}),
			responsesFrames("incomplete", `{"reason":"content_filter"}`, responsesText), false, "content_filter"},
		"responses no reason": {overResponses(responses.Options{}),
			responsesFrames("incomplete", `null`, responsesText), false, "response incomplete"},
		"messages max_tokens":     {overMessages, messagesFrames("max_tokens", messagesText), true, "max_output_tokens"},
		"messages refusal":        {overMessages, messagesFrames("refusal", messagesText), false, "content_filter"},
		"messages context window": {overMessages, messagesFrames("model_context_window_exceeded", messagesText), false, "context_window"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, c.over, c.reply)
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, MaxOutputTokens: 64}.Run(t.Context(), hi()))
			if r.err == nil || !strings.Contains(r.err.Error(), "incomplete") || !strings.Contains(r.err.Error(), c.want) {
				t.Fatalf("error = %v, want the incomplete response's, naming %q", r.err, c.want)
			}
			if got := errors.Is(r.err, agent.ErrMaxOutputTokens); got != c.limit {
				t.Errorf("error %v matches ErrMaxOutputTokens: %v, want %v", r.err, got, c.limit)
			}
			if r.deltas != "Done." || len(r.turns) != 0 || len(reqs()) != 1 {
				t.Errorf("deltas %q, %d turns, %d model calls, want the partial text, no turn, and one call", r.deltas, len(r.turns), len(reqs()))
			}
		})
	}
}

func TestRunSendsAResultOfEmptyTextAsAnEmptyString(t *testing.T) {
	formats := map[string]struct {
		over        connect
		first, last aitest.Reply
		member      string
		want        string
	}{
		"completions": {overCompletions, chatFrames("tool_calls", chatCall), chatFrames("stop", chatText),
			"messages", `{"role":"tool","tool_call_id":"c1","content":""}`},
		"responses": {overResponses(responses.Options{}),
			responsesFrames("completed", "null", responsesCall), responsesFrames("completed", "null", responsesText),
			"input", `{"type":"function_call_output","call_id":"c1","output":""}`},
		"messages": {overMessages, messagesFrames("tool_use", messagesCall), messagesFrames("end_turn", messagesText),
			"messages", `{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":""}]}`},
	}
	results := map[string]tool.Result{
		"no parts":           {},
		"one empty part":     tool.Text(""),
		"several, all empty": {Parts: []protocol.ContentPart{protocol.InputText{}, protocol.InputText{}}},
	}
	for format, c := range formats {
		for name, result := range results {
			t.Run(format+" "+name, func(t *testing.T) {
				client, reqs := serveOver(t, c.over, c.first, c.last)
				silent := tool.Tool{Name: "lookup", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
					return result, nil
				}}
				answered(t, agent.Agent{
					Client: client, Model: "agent", MaxCalls: 2, MaxOutputTokens: 64, Trusted: sources(silent),
				}.Run(t.Context(), hi()))
				if len(reqs()) != 2 {
					t.Fatalf("model calls = %d, want 2", len(reqs()))
				}
				sent := elements(t, reqs()[1], c.member)
				if got := canonical(t, string(sent[len(sent)-1])); got != canonical(t, c.want) {
					t.Errorf("sent result = %s, want %s", got, canonical(t, c.want))
				}
			})
		}
	}
}

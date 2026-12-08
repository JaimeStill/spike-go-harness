package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
)

func quoted(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func chatLookup(t *testing.T, args string) aitest.RawReply {
	t.Helper()
	return chatFrames("tool_calls", strings.Replace(chatCall, `"{\"q\":\"x\"}"`, quoted(t, args), 1))
}

func responsesLookup(t *testing.T, args string) aitest.RawReply {
	t.Helper()
	item := outputItem{added: responsesCall.added, done: strings.Replace(responsesCall.done, `"{\"q\":\"x\"}"`, quoted(t, args), 1)}
	if args != "" {
		item.deltas = []string{strings.Replace(responsesCall.deltas[0], `"{\"q\":\"x\"}"`, quoted(t, args), 1)}
	}
	return responsesFrames("completed", "null", item)
}

func messagesLookup(t *testing.T, args string) aitest.RawReply {
	t.Helper()
	return messagesFrames("tool_use", []string{messagesCall[0], strings.Replace(messagesCall[1], `"{\"q\":\"x\"}"`, quoted(t, args), 1)})
}

func sentArguments(t *testing.T, req aitest.Request) []string {
	t.Helper()
	var body struct {
		Input []struct {
			Type      string `json:"type"`
			Arguments string `json:"arguments"`
		} `json:"input"`
		Messages []struct {
			Content   jsontext.Value `json:"content"`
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
	for _, item := range body.Input {
		if item.Type == "function_call" {
			sent = append(sent, item.Arguments)
		}
	}
	for _, m := range body.Messages {
		for _, c := range m.ToolCalls {
			sent = append(sent, c.Function.Arguments)
		}
		if m.Content.Kind() != jsontext.KindBeginArray {
			continue
		}
		var blocks []struct {
			Type  string         `json:"type"`
			Input jsontext.Value `json:"input"`
		}
		if err := json.Unmarshal(m.Content, &blocks); err != nil {
			t.Fatal(err)
		}
		for _, b := range blocks {
			if b.Type == "tool_use" {
				sent = append(sent, string(b.Input))
			}
		}
	}
	return sent
}

func TestArgumentsThatAreNotAnObjectAreSentInOne(t *testing.T) {
	formats := map[string]struct {
		over connect
		call func(*testing.T, string) aitest.RawReply
		text aitest.RawReply
	}{
		"completions": {overCompletions, chatLookup, chatFrames("stop", chatText)},
		"responses":   {overResponses(responses.Options{}), responsesLookup, responsesFrames("completed", "null", responsesText)},
		"messages":    {overMessages, messagesLookup, messagesFrames("end_turn", messagesText)},
	}
	cases := map[string]struct {
		args, kept, sent string
	}{
		"truncated object":    {`{"q":`, `"{\"q\":"`, `{"invalid_arguments":"{\"q\":"}`},
		"repeated name":       {`{"q":1,"q":2}`, `"{\"q\":1,\"q\":2}"`, `{"invalid_arguments":"{\"q\":1,\"q\":2}"}`},
		"plain text":          {"look <up> é", `"look <up> é"`, `{"invalid_arguments":"look <up> é"}`},
		"string":              {`"x"`, `"x"`, `{"invalid_arguments":"x"}`},
		"array":               {`["q",{"b":1,"a":2}]`, `["q",{"b":1,"a":2}]`, `{"invalid_arguments":["q",{"b":1,"a":2}]}`},
		"number":              {`12345678901234567890.10`, `12345678901234567890.10`, `{"invalid_arguments":12345678901234567890.10}`},
		"boolean":             {`true`, `true`, `{"invalid_arguments":true}`},
		"null":                {`null`, `null`, `{"invalid_arguments":null}`},
		"object":              {`{"q":"x","a":1.0}`, `{"q":"x","a":1.0}`, `{"q":"x","a":1.0}`},
		"object of that name": {`{"invalid_arguments":[1]}`, `{"invalid_arguments":[1]}`, `{"invalid_arguments":[1]}`},
		"none":                {"", "", `{}`},
	}
	for format, f := range formats {
		for name, c := range cases {
			object := c.sent == c.args || c.args == ""
			start := func(t *testing.T, replies ...aitest.Reply) (a agent.Agent, reqs func() []aitest.Request, ran, decided *[]string) {
				t.Helper()
				client, reqs := serveOver(t, f.over, replies...)
				ran, decided = new([]string), new([]string)
				return agent.Agent{
					Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 1, MaxOutputTokens: 64, Trusted: sources(lookup(ran)),
					Policy: policy.Func(func(_ context.Context, call policy.Call) (policy.Effect, error) {
						*decided = append(*decided, string(call.Arguments))
						return policy.Allow, nil
					}),
				}, reqs, ran, decided
			}
			checkSent := func(t *testing.T, reqs []aitest.Request, n int) {
				t.Helper()
				if len(reqs) != n {
					t.Fatalf("requests with the call = %d, want %d", len(reqs), n)
				}
				for i, req := range reqs {
					if got := sentArguments(t, req); !slices.Equal(got, []string{c.sent}) {
						t.Errorf("request %d with the call sends arguments %q, want %s", i+1, got, c.sent)
					}
				}
			}
			checkKept := func(t *testing.T, in agent.Answer, kept string) {
				t.Helper()
				var got []string
				for _, item := range in.Session.Items() {
					if fc, ok := item.(protocol.FunctionCall); ok {
						got = append(got, fc.Arguments)
					}
				}
				if !slices.Equal(got, []string{kept}) {
					t.Errorf("the session holds arguments %q, want %q", got, kept)
				}
			}
			checkDecided := func(t *testing.T, ran, decided []string) {
				t.Helper()
				var want []string
				if object {
					want = []string{c.args}
					if c.args == "" {
						want = []string{"{}"}
					}
				}
				if !slices.Equal(decided, want) || !slices.Equal(ran, want) {
					t.Errorf("the policy saw %q and the tool ran with %q, want %q for both", decided, ran, want)
				}
			}
			t.Run(fmt.Sprintf("%s %s from the model, on a repeat and in a later answer", format, name), func(t *testing.T) {
				a, reqs, ran, decided := start(t, f.call(t, c.args), dropped(f.text, 1), f.text, f.text)
				in := hi(t)
				r := answered(t, a.Run(t.Context(), in))
				if len(r.calls) != 1 || r.calls[0].Arguments != c.kept || !reflect.DeepEqual(r.turns[0].Output[0], protocol.Item(r.calls[0])) {
					t.Errorf("yielded calls %+v and turn output %+v, want both with arguments %s", r.calls, r.turns[0].Output, c.kept)
				}
				if refused := strings.Contains(text(r.results[0]), "not a JSON object"); refused == object {
					t.Errorf("output = %q, refused %v, want %v", text(r.results[0]), refused, !object)
				}
				if started := slices.ContainsFunc(r.stored, func(e session.Entry) bool { _, ok := e.Data.(session.ToolStart); return ok }); started != object {
					t.Errorf("a ToolStart was stored %v, want %v", started, object)
				}
				in.Input = []protocol.Item{user("and then?")}
				answered(t, a.Run(t.Context(), in))
				checkSent(t, reqs()[1:], 3)
				checkKept(t, in, c.kept)
				checkDecided(t, *ran, *decided)
			})
			for source, put := range map[string]func(*testing.T, []protocol.Item) agent.Answer{
				"the session's history": func(t *testing.T, items []protocol.Item) agent.Answer { return holding(t, items...) },
				"the host's input": func(t *testing.T, items []protocol.Item) agent.Answer {
					in := hi(t)
					in.Input = items
					return in
				},
			} {
				t.Run(fmt.Sprintf("%s %s in %s", format, name, source), func(t *testing.T) {
					a, reqs, _, _ := start(t, f.text)
					in := put(t, []protocol.Item{
						protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: c.args},
						protocol.FunctionCallOutput{CallID: "c1", Output: "found"},
					})
					answered(t, a.Run(t.Context(), in))
					checkSent(t, reqs(), 1)
					checkKept(t, in, c.args)
				})
			}
			t.Run(fmt.Sprintf("%s %s in a call the host left waiting", format, name), func(t *testing.T) {
				a, reqs, ran, decided := start(t, f.text)
				waits := protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: c.args}
				in := holding(t, waits)
				add(t, in.Session, session.Stop{Suspended: []protocol.FunctionCall{waits}})
				answered(t, a.Resume(t.Context(), in, []agent.Decision{{CallID: "c1", Approve: true}}))
				checkSent(t, reqs(), 1)
				checkKept(t, in, c.args)
				checkDecided(t, *ran, *decided)
			})
		}
	}
}

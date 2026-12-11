package agent_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/responses"

	"github.com/JaimeStill/spike-go-harness/agent"
)

const (
	parseStem = "The model produced output that does not match the expected"

	askedAgain       = "Your last reply couldn't be parsed and was discarded. Answer again, either in plain text or with well-formed tool calls."
	askedAgainForced = "Your last reply couldn't be parsed and was discarded. Answer again with well-formed tool calls."
)

func parseFailure(code int, name string) string {
	return fmt.Sprintf(`{"code":%d,"message":"%s %s format","type":"server_error"}`, code, parseStem, name)
}

func unparsed(status int, name string) aitest.RawReply {
	return aitest.RawReply{Status: status, Body: []byte(`{"error":` + parseFailure(status, name) + `}`)}
}

func unparsedChat() aitest.RawReply {
	return frames(`{"choices":[{"delta":{"reasoning_content":"x"}}]}`,
		`{"error":{"code":500,"message":"The model produced output that does not match the expected peg-native format"}}`)
}

func checkSent(t *testing.T, reqs []aitest.Request, member string, want ...string) {
	t.Helper()
	if len(reqs) != len(want) {
		t.Fatalf("requests = %d, want %d", len(reqs), len(want))
	}
	first := members(t, reqs[0].Body)
	delete(first, member)
	for i, req := range reqs {
		rest := members(t, req.Body)
		if got := canonical(t, string(rest[member])); got != canonical(t, want[i]) {
			t.Errorf("request %d's %s = %s, want %s", i+1, member, got, canonical(t, want[i]))
		}
		delete(rest, member)
		if !reflect.DeepEqual(rest, first) {
			t.Errorf("request %d's other members = %s, want the first request's, %s", i+1, rest, first)
		}
	}
}

func TestAParseErrorIsRepeatedWithAMessageNothingKeeps(t *testing.T) {
	const (
		chatHi       = `{"role":"user","content":"hi"}`
		chatAsked    = `{"role":"user","content":"` + askedAgain + `"}`
		chatLooked   = `{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]},{"role":"tool","tool_call_id":"c1","content":"found"}`
		openHi       = `{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}`
		openAsked    = `{"type":"message","role":"user","content":[{"type":"input_text","text":"` + askedAgain + `"}]}`
		openLooked   = `{"type":"function_call","id":"fc_1","call_id":"c1","name":"lookup","arguments":"{\"q\":\"x\"}"},{"type":"function_call_output","call_id":"c1","output":"found"}`
		messageHi    = `{"type":"text","text":"hi"}`
		messageAsked = `{"type":"text","text":"` + askedAgain + `"}`
		messageUsed  = `{"role":"assistant","content":[{"type":"tool_use","id":"c1","name":"lookup","input":{"q":"x"}}]}`
		messageFound = `{"type":"tool_result","tool_use_id":"c1","content":"found"}`
	)
	anthropic := frames(messagesFrames("end_turn").Frames[0].Data,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"x"}}`)
	anthropic.Frames = append(anthropic.Frames, aitest.Frame{Event: "error", Data: parseFailure(500, "peg-gemma4")})
	formats := map[string]struct {
		over               connect
		look, text, broken aitest.RawReply
		member             string
		want               []string
	}{
		"completions": {overCompletions, chatFrames("tool_calls", chatCall), chatFrames("stop", chatText), unparsedChat(), "messages", []string{
			`[` + chatHi + `]`,
			`[` + chatHi + `,` + chatAsked + `]`,
			`[` + chatHi + `,` + chatLooked + `]`,
			`[` + chatHi + `,` + chatLooked + `,` + chatAsked + `]`,
		}},
		"responses": {overResponses(responses.Options{}), responsesFrames("completed", "null", responsesCall), responsesFrames("completed", "null", responsesText),
			frames(responsesFrames("completed", "null").Frames[0].Data,
				`{"type":"response.output_item.added","item":{"type":"reasoning","id":"rs_1","summary":[],"content":[],"status":"in_progress"}}`,
				`{"type":"response.reasoning_text.delta","item_id":"rs_1","delta":"x"}`,
				`{"error":`+parseFailure(500, "peg-gemma4")+`}`), "input", []string{
				`[` + openHi + `]`,
				`[` + openHi + `,` + openAsked + `]`,
				`[` + openHi + `,` + openLooked + `]`,
				`[` + openHi + `,` + openLooked + `,` + openAsked + `]`,
			}},
		"messages": {overMessages, messagesFrames("tool_use", messagesCall), messagesFrames("end_turn", messagesText), anthropic, "messages", []string{
			`[{"role":"user","content":[` + messageHi + `]}]`,
			`[{"role":"user","content":[` + messageHi + `,` + messageAsked + `]}]`,
			`[{"role":"user","content":[` + messageHi + `]},` + messageUsed + `,{"role":"user","content":[` + messageFound + `]}]`,
			`[{"role":"user","content":[` + messageHi + `]},` + messageUsed + `,{"role":"user","content":[` + messageFound + `,` + messageAsked + `]}]`,
		}},
	}
	for name, f := range formats {
		for form, failing := range map[string]aitest.RawReply{"a 500": unparsed(500, "peg-native"), "in a stream": f.broken} {
			t.Run(name+" "+form, func(t *testing.T) {
				client, reqs := serveOver(t, f.over, failing, f.look, failing, f.text)
				var looked []string
				in := hi(t)
				r := answered(t, agent.Agent{
					Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 1, MaxOutputTokens: 64, Trusted: sources(lookup(&looked)),
				}.Run(t.Context(), in))
				checkSent(t, reqs(), f.member, f.want...)
				if choice, ok := members(t, reqs()[0].Body)["tool_choice"]; ok {
					t.Errorf("tool_choice = %s, want none", choice)
				}
				want := []string{"start run", "appended 1", "repeat 1", "model 1", "appended 2", "call c1", "appended 1", "result c1", "turn 1", "repeat 2", "model 2", "appended 3", "turn 2", "answer"}
				if failing.Frames != nil {
					want = slices.Insert(slices.Insert(want, 9, "model 2"), 2, "model 1")
				}
				if got := kinds(r); !slices.Equal(got, want) {
					t.Errorf("events = %q, want %q", got, want)
				}
				var items []string
				for _, turn := range r.turns {
					for _, item := range turn.Input {
						t.Errorf("turn %d's input holds %+v, want none", turn.Call, item)
					}
				}
				for _, item := range in.Session.Items()[1:] {
					items = append(items, fmt.Sprintf("%T", item))
				}
				if want := []string{"protocol.FunctionCall", "protocol.FunctionCallOutput", "protocol.Message"}; !slices.Equal(items, want) {
					t.Errorf("after the question, the session holds %q, want %q", items, want)
				}
				if r.result.Response.OutputText() != "Done." || len(r.result.Response.Output) != 1 || len(looked) != 1 {
					t.Errorf("response = %+v after %d tool runs, want the completed reply alone after one", r.result.Response, len(looked))
				}
			})
		}
	}
}

func checkParseError(t *testing.T, err error, status int) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), parseStem+" peg-native format") || errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("error = %v, want the server's message, not matching io.ErrUnexpectedEOF", err)
	}
	e, ok := errors.AsType[*ai.APIError](err)
	if ok != (status != 0) || ok && e.Status != status {
		t.Errorf("error %v holds the *ai.APIError %+v, want status %d, 0 for none", err, e, status)
	}
}

func TestMaxRepeatsLimitsParseErrors(t *testing.T) {
	const first, repeated = `[{"role":"user","content":"hi"}]`, `[{"role":"user","content":"hi"},{"role":"user","content":"` + askedAgain + `"}]`
	forms := map[string]struct {
		reply  aitest.RawReply
		status int
	}{
		"a 500":       {unparsed(500, "peg-native"), http.StatusInternalServerError},
		"in a stream": {unparsedChat(), 0},
	}
	for name, f := range forms {
		for limit, sent := range [][]string{{first}, {first, repeated}, {first, repeated, repeated}} {
			t.Run(fmt.Sprintf("%s at %d", name, limit), func(t *testing.T) {
				client, reqs := serveOver(t, overCompletions, f.reply)
				r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: limit}.Run(t.Context(), hi(t)))
				checkSent(t, reqs(), "messages", sent...)
				checkParseError(t, r.err, f.status)
				if len(r.repeats) != limit || len(r.turns) != 0 {
					t.Errorf("repeats %d, turns %d, want %d and none", len(r.repeats), len(r.turns), limit)
				}
				for _, repeat := range r.repeats {
					checkParseError(t, repeat.Cause, f.status)
				}
			})
		}
	}
}

func TestParseErrorsAndBrokenStreamsShareTheLimitAndTheMessage(t *testing.T) {
	const first, repeated = `[{"role":"user","content":"hi"}]`, `[{"role":"user","content":"hi"},{"role":"user","content":"` + askedAgain + `"}]`
	parse, broken, done := unparsed(500, "peg-native"), dropped(chatFrames("stop", chatText), 1), chatFrames("stop", chatText)
	cases := map[string]struct {
		replies []aitest.Reply
		limit   int
		sent    []string
		broke   []bool
		fails   bool
	}{
		"a parse error, then a break":        {[]aitest.Reply{parse, broken, done}, 2, []string{first, repeated, repeated}, []bool{false, true}, false},
		"a break, then a parse error":        {[]aitest.Reply{broken, parse, done}, 2, []string{first, first, repeated}, []bool{true, false}, false},
		"a parse error, then the last break": {[]aitest.Reply{parse, broken, done}, 1, []string{first, repeated}, []bool{false}, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, overCompletions, c.replies...)
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: c.limit}.Run(t.Context(), hi(t)))
			checkSent(t, reqs(), "messages", c.sent...)
			if errors.Is(r.err, io.ErrUnexpectedEOF) != c.fails || (r.err != nil) != c.fails {
				t.Errorf("error = %v, want the break's: %v", r.err, c.fails)
			}
			var broke []bool
			for _, repeat := range r.repeats {
				broke = append(broke, errors.Is(repeat.Cause, io.ErrUnexpectedEOF))
			}
			if !slices.Equal(broke, c.broke) {
				t.Errorf("the repeats' causes are breaks: %v, want %v", broke, c.broke)
			}
		})
	}
}

func TestAForcedParseErrorIsRepeatedForcedWithoutInvitingText(t *testing.T) {
	const first, repeated = `[{"role":"user","content":"hi"}]`, `[{"role":"user","content":"hi"},{"role":"user","content":"` + askedAgainForced + `"}]`
	for name, failing := range map[string]aitest.RawReply{"a 500": unparsed(500, "peg-native"), "in a stream": unparsedChat()} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, overCompletions, failing, toolReply(t, call{"c1", "submit", `{}`}))
			var submitted []string
			r := answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 1, FinalTool: "submit", Trusted: sources(submit(&submitted)),
			}.Run(t.Context(), hi(t)))
			checkSent(t, reqs(), "messages", first, repeated)
			if got := string(members(t, reqs()[0].Body)["tool_choice"]); got != `"required"` {
				t.Errorf("tool_choice = %s, want \"required\"", got)
			}
			checkFinal(t, r.result, "c1", "submitted")
			if len(r.turns) != 1 || len(r.turns[0].Input) != 0 || len(r.turns[0].Output) != 1 {
				t.Errorf("turns = %+v, want one, of the final call alone", r.turns)
			}
		})
	}
}

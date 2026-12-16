package agent_test

import (
	"encoding/json/v2"
	"fmt"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"
)

func quotedJSON(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheNextAnswerSendsAPersonsEditAsACallAndItsOutput(t *testing.T) {
	for name, c := range map[string]struct {
		over   connect
		reply  aitest.Reply
		member string
		want   func(id, arguments, quoted, told string) []string
	}{
		"completions": {overCompletions, chatFrames("stop", chatText), "messages", func(id, _, quoted, told string) []string {
			return []string{
				`{"role":"user","content":"hi"}`,
				`{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"save_artifact","arguments":"{}"}}]}`,
				`{"role":"tool","tool_call_id":"c1","content":"saved"}`,
				fmt.Sprintf(`{"role":"assistant","content":"Done.","tool_calls":[{"id":%q,"type":"function","function":{"name":"save_artifact","arguments":%s}}]}`, id, quoted),
				fmt.Sprintf(`{"role":"tool","tool_call_id":%q,"content":%s}`, id, told),
				`{"role":"user","content":"go on"}`,
			}
		}},
		"responses": {overResponses(responses.Options{}), responsesFrames("completed", "null", responsesText), "input", func(id, _, quoted, told string) []string {
			return []string{
				`{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}`,
				`{"type":"function_call","call_id":"c1","name":"save_artifact","arguments":"{}"}`,
				`{"type":"function_call_output","call_id":"c1","output":"saved"}`,
				`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done."}]}`,
				fmt.Sprintf(`{"type":"function_call","call_id":%q,"name":"save_artifact","arguments":%s}`, id, quoted),
				fmt.Sprintf(`{"type":"function_call_output","call_id":%q,"output":%s}`, id, told),
				`{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}`,
			}
		}},
		"messages": {overMessages, messagesFrames("end_turn", messagesText), "messages", func(id, arguments, _, told string) []string {
			return []string{
				`{"role":"user","content":[{"type":"text","text":"hi"}]}`,
				`{"role":"assistant","content":[{"type":"tool_use","id":"c1","name":"save_artifact","input":{}}]}`,
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":"saved"}]}`,
				fmt.Sprintf(`{"role":"assistant","content":[{"type":"text","text":"Done."},{"type":"tool_use","id":%q,"name":"save_artifact","input":%s}]}`, id, arguments),
				fmt.Sprintf(`{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":%s},{"type":"text","text":"go on"}]}`, id, told),
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			sessions := inMemory(t)
			s := create(t, sessions, user("hi"), protocol.FunctionCall{CallID: "c1", Name: "save_artifact", Arguments: `{}`})
			add(t, s, session.Item{
				Item:      protocol.FunctionCallOutput{CallID: "c1", Output: "saved"},
				Artifacts: []session.Artifact{{Name: "a.md", Type: "text/markdown", Data: []byte("one")}},
			}, session.Item{Item: protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: "Done."}}}})
			saved, err := artifact.SaveEdit(t.Context(), s, artifact.Types{}, session.Artifacts(s.Branch())[0], []byte("two"))
			if err != nil {
				t.Fatal(err)
			}
			made := saved.Entries[0].Data.(session.Item).Item.(protocol.FunctionCall)
			told := text(saved.Entries[1].Data.(session.Item).Item.(protocol.FunctionCallOutput))

			client, reqs := serveOver(t, c.over, c.reply)
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxOutputTokens: 64}
			answered(t, a.Run(t.Context(), agent.Answer{Session: open(t, sessions, s.ID()), Input: []protocol.Item{user("go on")}}))
			sent := elements(t, reqs()[0], c.member)
			want := c.want(made.CallID, made.Arguments, quotedJSON(t, made.Arguments), quotedJSON(t, told))
			if len(sent) != len(want) {
				t.Fatalf("the request's %s = %s, want %d", c.member, sent, len(want))
			}
			for i := range want {
				if got := canonical(t, string(sent[i])); got != canonical(t, want[i]) {
					t.Errorf("the request's %s[%d] = %s, want %s", c.member, i, got, canonical(t, want[i]))
				}
			}
		})
	}
}

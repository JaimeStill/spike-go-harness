package skill_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func serve(t *testing.T, replies ...aitest.Reply) (*ai.Client, func() []aitest.ChatRequest) {
	t.Helper()
	var mu sync.Mutex
	var got []aitest.ChatRequest
	e := aitest.Serve(t, aitest.Routes{ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, req)
		return replies[min(req.Arrival, len(replies))-1]
	}})
	client, err := ai.New(e.URL(), &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return client, func() []aitest.ChatRequest {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

type step struct{ tool, args string }

func calling(t *testing.T, steps ...step) aitest.Reply {
	t.Helper()
	var calls []any
	for i, s := range steps {
		calls = append(calls, map[string]any{
			"index": i, "id": fmt.Sprintf("c%d", i), "type": "function", "function": map[string]any{"name": s.tool, "arguments": s.args},
		})
	}
	frame := func(delta map[string]any, finish any) aitest.Frame {
		raw, err := json.Marshal(map[string]any{"id": "c", "object": "chat.completion.chunk", "model": "agent",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		if err != nil {
			t.Error(err)
		}
		return aitest.Frame{Data: string(raw)}
	}
	return aitest.RawReply{Frames: []aitest.Frame{
		frame(map[string]any{"role": "assistant", "tool_calls": calls}, nil), frame(map[string]any{}, "tool_calls"), {Data: "[DONE]"},
	}}
}

func TestTheModelIsSentTheCatalogAndListsIt(t *testing.T) {
	client, requests := serve(t, calling(t, step{"skill_list", "{}"}), aitest.ChatReply{Text: "done"})
	s := newSession(t)
	a := answerOn(t, t.Context(), library(t, skill.Options{}, skill.Named{
		Name: "harness-lab", Source: skill.FS(tree(map[string]string{"artifact-page/SKILL.md": header("artifact-page", "Writes a page.")})),
	}), s)
	question := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "hi"}}}
	for _, err := range (agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2, Instructions: "Be brief.\n\n" + a.Instructions,
		Trusted: []tool.Source{a.Tools},
	}).Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{question}}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := requests()
	if len(got) != 2 {
		t.Fatalf("%d model calls, want 2", len(got))
	}
	line := "- harness-lab:artifact-page: Writes a page.\n"
	if system := got[0].Messages[0]; system.Role != "system" || system.Text != "Be brief.\n\n"+intro+line {
		t.Errorf("the model's first message is %+v, want the catalog", system)
	}
	if last := got[1].Messages[len(got[1].Messages)-1]; last.Role != "tool" || !strings.Contains(last.Text, line) {
		t.Errorf("the model read %+v from skill_list, want the catalog's line", last)
	}
}

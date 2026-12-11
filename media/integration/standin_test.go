//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

const (
	standInToken = "stand-in"

	wavHeader     = 44
	bytesPerMilli = 32
)

type script struct {
	images map[string]string
	hears  func(wav []byte) string
	asked  int
	says   string
}

func serve(t *testing.T, s script) map[live.Alias]string {
	t.Helper()
	urls := map[live.Alias]string{}
	for alias, reply := range map[live.Alias]func(aitest.ChatRequest) aitest.Reply{
		live.Agent: s.answer, live.Vision: s.describe, live.Audio: s.transcribe,
	} {
		urls[alias] = aitest.Serve(t, aitest.Routes{ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			if req.Model != string(alias) {
				return aitest.ErrorReply{Status: http.StatusNotFound, Message: "unknown model " + req.Model}
			}
			return reply(req)
		}}).URL()
	}
	return urls
}

func (s script) answer(req aitest.ChatRequest) aitest.Reply {
	var outputs []string
	for _, m := range req.Messages {
		if m.Role == "tool" {
			outputs = append(outputs, m.Text)
		}
	}
	switch {
	case len(outputs) == 0:
		return views()
	case s.says != "":
		return said(s.says)
	case len(s.images) > 1:
		return said(outputs[s.asked])
	}
	return said(outputs[len(outputs)-1])
}

func (s script) describe(req aitest.ChatRequest) aitest.Reply {
	for word, image := range s.images {
		for _, m := range req.Messages {
			if len(m.Images) == 1 && string(m.Images[0].Data) == image {
				return said("It shows " + word + ".")
			}
		}
	}
	return said("It shows no word.")
}

func (s script) transcribe(req aitest.ChatRequest) aitest.Reply {
	for _, m := range req.Messages {
		if len(m.Audio) == 1 && s.hears != nil {
			return said(s.hears(m.Audio[0].Data))
		}
	}
	return said("No clip came.")
}

func said(text string) aitest.Reply {
	return aitest.ChatReply{Text: text, PromptTokens: 16, CompletionTokens: 16, TotalTokens: 32}
}

func views() aitest.Reply {
	var frames []aitest.Frame
	for _, choice := range []any{
		map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index": 0, "id": "call_view", "type": "function",
			"function": map[string]any{"name": "fs_view", "arguments": `{"path":"` + fileName + `"}`},
		}}}},
		map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"},
	} {
		data, err := json.Marshal(map[string]any{"id": "chat", "object": "chat.completion.chunk", "model": "agent", "choices": []any{choice}})
		if err != nil {
			return aitest.ErrorReply{Message: err.Error()}
		}
		frames = append(frames, aitest.Frame{Data: string(data)})
	}
	return aitest.RawReply{Frames: append(frames, aitest.Frame{Data: "[DONE]"})}
}

func (r recording) reader(whole []byte) func(wav []byte) string {
	type spoken struct {
		at   int
		word string
	}
	var all []spoken
	start := 0
	for i, line := range r.Transcript {
		end, next := r.Duration, 0
		if i < len(r.Gaps) {
			end, next = r.Gaps[i].Start, r.Gaps[i].End
		}
		words := strings.Fields(line)
		for n, word := range words {
			all = append(all, spoken{start + (2*n+1)*(end-start)/(2*len(words)), word})
		}
		start = next
	}
	return func(wav []byte) string {
		offset := bytes.Index(whole[wavHeader:], wav[wavHeader:])
		if offset < 0 {
			return "a clip that isn't a part of the recording"
		}
		from, to := offset/bytesPerMilli, (offset+len(wav)-wavHeader)/bytesPerMilli
		var heard []string
		for _, s := range all {
			if s.at >= from && s.at < to {
				heard = append(heard, s.word)
			}
		}
		return strings.Join(heard, " ")
	}
}

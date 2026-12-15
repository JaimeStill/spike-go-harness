//go:build integration

package integration_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
)

const standInToken = "stand-in"

type (
	object = map[string]any
	args   = map[string]any
)

type seen struct {
	asked   string
	outputs []string
	summary bool
}

type move struct {
	tool string
	args args
	text string
}

func calls(tool string, a args) move { return move{tool: tool, args: a} }

func says(text string) move { return move{text: text} }

func serve(t *testing.T, script func(seen) move) string {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{Raw: map[string]func(context.Context, aitest.RawRequest) aitest.Reply{
		"responses": func(_ context.Context, req aitest.RawRequest) aitest.Reply {
			if req.Request.Header.Get("Authorization") != "Bearer "+standInToken {
				return aitest.ErrorReply{Status: http.StatusUnauthorized, Message: "unknown key"}
			}
			in, err := readRequest(req.Request.Body)
			if err != nil {
				return aitest.ErrorReply{Status: http.StatusBadRequest, Message: err.Error()}
			}
			m, tokens := script(in), len(req.Request.Body)/4
			if m.tool == "" {
				return streamed(tokens,
					object{"type": "message", "id": "msg", "role": "assistant", "status": "in_progress", "content": []any{}},
					object{"type": "message", "id": "msg", "role": "assistant", "status": "completed", "content": []any{object{"type": "output_text", "text": m.text}}},
					object{"type": "response.content_part.added", "item_id": "msg", "part": object{"type": "output_text", "text": ""}},
					object{"type": "response.output_text.delta", "item_id": "msg", "delta": m.text})
			}
			raw, err := json.Marshal(m.args)
			if err != nil {
				return aitest.ErrorReply{Message: err.Error()}
			}
			opened := object{"type": "function_call", "id": "fc", "call_id": fmt.Sprintf("call_%d", req.Arrival), "name": m.tool, "arguments": "", "status": "in_progress"}
			done := maps.Clone(opened)
			done["arguments"], done["status"] = string(raw), "completed"
			return streamed(tokens, opened, done, object{"type": "response.function_call_arguments.delta", "item_id": "fc", "delta": string(raw)})
		},
	}}).URL()
}

func readRequest(raw []byte) (seen, error) {
	var body struct {
		Tools []struct{} `json:"tools"`
		Input []struct {
			Role    string         `json:"role"`
			Content jsontext.Value `json:"content"`
			Output  string         `json:"output"`
			Type    string         `json:"type"`
		} `json:"input"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return seen{}, err
	}
	in := seen{summary: len(body.Tools) == 0}
	for _, item := range body.Input {
		if item.Type == "function_call_output" {
			in.outputs = append(in.outputs, item.Output)
		}
		if item.Role == "user" {
			in.asked = string(item.Content)
		}
	}
	return in, nil
}

func streamed(tokens int, opened, done object, deltas ...object) aitest.Reply {
	events := []object{
		{"type": "response.created", "response": object{"id": "resp", "model": "stand-in", "status": "in_progress", "output": []any{}}},
		{"type": "response.output_item.added", "item": opened},
	}
	events = append(events, deltas...)
	events = append(events,
		object{"type": "response.output_item.done", "item": done},
		object{"type": "response.completed", "response": object{"id": "resp", "model": "stand-in", "status": "completed", "output": []any{done},
			"usage": object{"input_tokens": tokens, "output_tokens": 16, "total_tokens": tokens + 16}}})
	var frames []aitest.Frame
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return aitest.ErrorReply{Message: err.Error()}
		}
		frames = append(frames, aitest.Frame{Event: e["type"].(string), Data: string(data)})
	}
	return aitest.RawReply{Frames: frames}
}

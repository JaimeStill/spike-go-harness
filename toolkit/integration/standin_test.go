//go:build integration

package integration_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
)

const standInToken = "stand-in"

var logNamed = regexp.MustCompile(`\.commands/[a-z2-7]+\.log`)

type object = map[string]any

type step func(last string) (tool string, a args)

func does(tool string, a args) step {
	return func(string) (string, args) { return tool, a }
}

func sh(command string) step {
	return does("run_command", args{"command": command, "description": "rehearse"})
}

func steps(all ...step) func(string) []step {
	return func(string) []step { return all }
}

func serve(t *testing.T, script []step) string {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{Raw: map[string]func(context.Context, aitest.RawRequest) aitest.Reply{
		"responses": func(_ context.Context, req aitest.RawRequest) aitest.Reply {
			if req.Request.Header.Get("Authorization") != "Bearer "+standInToken {
				return aitest.ErrorReply{Status: http.StatusUnauthorized, Message: "unknown key"}
			}
			var body struct {
				Input []struct {
					Output string `json:"output"`
				} `json:"input"`
			}
			if err := json.Unmarshal(req.Request.Body, &body); err != nil || len(body.Input) == 0 {
				return aitest.ErrorReply{Status: http.StatusBadRequest, Message: fmt.Sprintf("no input: %v", err)}
			}
			if req.Arrival > len(script) {
				const text = "Done."
				return reply(
					object{"type": "message", "id": "msg", "role": "assistant", "status": "in_progress", "content": []any{}},
					object{"type": "message", "id": "msg", "role": "assistant", "status": "completed", "content": []any{object{"type": "output_text", "text": text}}},
					object{"type": "response.content_part.added", "item_id": "msg", "part": object{"type": "output_text", "text": ""}},
					object{"type": "response.output_text.delta", "item_id": "msg", "delta": text})
			}
			name, a := script[req.Arrival-1](body.Input[len(body.Input)-1].Output)
			raw, err := json.Marshal(a)
			if err != nil {
				return aitest.ErrorReply{Message: err.Error()}
			}
			opened := object{"type": "function_call", "id": "fc", "call_id": fmt.Sprintf("call_%d", req.Arrival), "name": name, "arguments": "", "status": "in_progress"}
			done := maps.Clone(opened)
			done["arguments"], done["status"] = string(raw), "completed"
			return reply(opened, done, object{"type": "response.function_call_arguments.delta", "item_id": "fc", "delta": string(raw)})
		},
	}}).URL()
}

func reply(opened, done object, deltas ...object) aitest.Reply {
	events := []object{
		{"type": "response.created", "response": object{"id": "resp", "model": "stand-in", "status": "in_progress", "output": []any{}}},
		{"type": "response.output_item.added", "item": opened},
	}
	events = append(events, deltas...)
	events = append(events,
		object{"type": "response.output_item.done", "item": done},
		object{"type": "response.completed", "response": object{"id": "resp", "model": "stand-in", "status": "completed", "output": []any{done},
			"usage": object{"input_tokens": 16, "output_tokens": 16, "total_tokens": 32}}})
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

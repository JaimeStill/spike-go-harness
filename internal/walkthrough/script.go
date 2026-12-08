package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/JaimeStill/spike-go-harness/tool"
)

var publish = tool.Tool{
	Name:        "publish",
	Description: "Publishes a page.",
	Parameters:  jsontext.Value(`{"type":"object","properties":{"page":{"type":"string"}},"required":["page"]}`),
	Key:         "page",
	Run: func(_ context.Context, call tool.Call) (tool.Result, error) {
		if err := call.Scratch.WriteFile(call.ID+".json", call.Arguments, 0o600); err != nil {
			return tool.Result{}, err
		}
		return tool.Text("published"), nil
	},
}

type scripted struct{}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (scripted) RoundTrip(req *http.Request) (*http.Response, error) {
	defer func() { _ = req.Body.Close() }()
	var sent struct {
		Messages []message `json:"messages"`
	}
	if err := json.UnmarshalRead(req.Body, &sent); err != nil {
		return nil, err
	}
	delta, finish := reply(sent.Messages)
	chunk, err := json.Marshal(map[string]any{
		"id": "scripted", "object": "chat.completion.chunk", "model": "scripted",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
	})
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(fmt.Sprintf("data: %s\n\ndata: [DONE]\n\n", chunk))),
		Request:    req,
	}, nil
}

func reply(messages []message) (delta map[string]any, finish string) {
	last := messages[len(messages)-1]
	if last.Role == "tool" {
		return map[string]any{"content": "The tool said: " + last.Content}, "stop"
	}
	if page, ok := strings.CutPrefix(last.Content, "publish "); ok {
		args, _ := json.Marshal(map[string]string{"page": page})
		return map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": fmt.Sprintf("call-%d", len(messages)), "type": "function",
			"function": map[string]any{"name": "publish", "arguments": string(args)},
		}}}, "tool_calls"
	}
	if names, ok := strings.CutPrefix(last.Content, "run "); ok {
		var calls []any
		for i, name := range strings.Split(names, ", ") {
			calls = append(calls, map[string]any{
				"index": i, "id": fmt.Sprintf("call-%d-%d", len(messages), i+1), "type": "function",
				"function": map[string]any{"name": name, "arguments": "{}"},
			})
		}
		return map[string]any{"tool_calls": calls}, "tool_calls"
	}
	var asked []string
	for _, m := range messages {
		if m.Role == "user" {
			asked = append(asked, fmt.Sprintf("%q", m.Content))
		}
	}
	return map[string]any{"content": "You asked " + strings.Join(asked, ", then ")}, "stop"
}

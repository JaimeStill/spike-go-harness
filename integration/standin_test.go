//go:build integration

package integration_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

const (
	standInToken     = "stand-in"
	standInReasoning = "The user wants it looked up."
	standInEncrypted = "c3RhbmQtaW4="
)

type scripted struct {
	reasoning bool
	text      string
	calls     []string
	cut       bool
	input     int
}

func serveStandIn(w http.ResponseWriter, r *http.Request) {
	alias, route, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/v1/")
	body, err := io.ReadAll(r.Body)
	switch {
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case r.Header.Get("Authorization") != "Bearer "+standInToken:
		http.Error(w, "unknown key", http.StatusUnauthorized)
		return
	case !ok || r.Method != http.MethodPost || alias == string(live.Frontier) && route == "messages":
		http.Error(w, "no such route", http.StatusNotFound)
		return
	}
	s, err := read(route, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if route == "responses" {
		for id, output := range s.outputs {
			if jsontext.Value(output).Kind() != jsontext.KindString {
				http.Error(w, fmt.Sprintf("function_call_output %s: output should be a string, not %s", id, output), http.StatusBadRequest)
				return
			}
		}
	}
	reply := script(live.Alias(alias), s)
	reply.input = len(body) * 2 / 9
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range frames(live.Alias(alias), route, reply) {
		data, err := json.Marshal(e)
		if err != nil {
			panic(err)
		}
		if name, ok := e["type"]; ok {
			_, _ = fmt.Fprintf(w, "event: %s\n", name)
		}
		_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
	}
	if route == "chat/completions" {
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}
}

func script(alias live.Alias, s sent) scripted {
	r := scripted{reasoning: alias == live.Agent || s.effort != ""}
	switch {
	case s.limit <= 16:
		r.text, r.cut = "The keeper climbed", true
	case len(s.tools) == 0 || len(s.outputs) > 0 && !slices.Contains(s.tools, finalTool):
		r.text = "done"
	case len(s.outputs) > 0:
		r.calls = []string{finalTool}
	case alias == live.Frontier && s.parallel != nil && *s.parallel:
		r.calls = []string{s.tools[0], s.tools[0]}
	default:
		r.calls = []string{s.tools[0]}
	}
	return r
}

type object = map[string]any

func callID(i int, name string) string { return fmt.Sprintf("call_%s_%d", name, i) }

const standInArguments = `{"city":"Bergen"}`

func frames(alias live.Alias, route string, r scripted) []object {
	switch route {
	case "chat/completions":
		return completionsFrames(r)
	case "responses":
		return responsesFrames(alias, r)
	}
	return messagesFrames(r)
}

func completionsFrames(r scripted) []object {
	var out []object
	chunk := func(delta object, finish any) {
		out = append(out, object{"id": "chat", "model": "stand-in", "choices": []object{{"index": 0, "delta": delta, "finish_reason": finish}}})
	}
	chunk(object{"role": "assistant"}, nil)
	if r.reasoning {
		chunk(object{"reasoning_content": standInReasoning}, nil)
	}
	if r.text != "" {
		chunk(object{"content": r.text}, nil)
	}
	finish := "stop"
	for i, name := range r.calls {
		chunk(object{"tool_calls": []object{{"index": i, "id": callID(i, name), "type": "function",
			"function": object{"name": name, "arguments": standInArguments}}}}, nil)
		finish = "tool_calls"
	}
	if r.cut {
		finish = "length"
	}
	chunk(object{}, finish)
	return append(out, object{"id": "chat", "model": "stand-in", "choices": []object{},
		"usage": object{"prompt_tokens": r.input, "completion_tokens": 16, "total_tokens": r.input + 16}})
}

func responsesFrames(alias live.Alias, r scripted) []object {
	out := []object{{"type": "response.created", "response": object{"id": "resp", "model": "stand-in", "status": "in_progress", "output": []object{}}}}
	var items []object
	add := func(item object, deltas string) {
		at := object{"output_index": len(items), "item_id": item["id"], "content_index": 0}
		emit := func(event string, members object) {
			e := object{"type": event}
			maps.Copy(e, at)
			maps.Copy(e, members)
			out = append(out, e)
		}
		opened := maps.Clone(item)
		opened["status"] = "in_progress"
		content, _ := item["content"].([]object)
		if content != nil {
			opened["content"] = []object{}
		}
		if item["type"] == "function_call" {
			opened["arguments"] = ""
		}
		emit("response.output_item.added", object{"item": opened})
		for _, part := range content {
			blank := maps.Clone(part)
			blank["text"] = ""
			emit("response.content_part.added", object{"part": blank})
			emit(deltas+".delta", object{"delta": part["text"]})
			emit(deltas+".done", object{"text": part["text"]})
			emit("response.content_part.done", object{"part": part})
		}
		if item["type"] == "function_call" {
			emit(deltas+".delta", object{"delta": item["arguments"]})
			emit(deltas+".done", object{"arguments": item["arguments"]})
		}
		emit("response.output_item.done", object{"item": item})
		items = append(items, item)
	}
	status := "completed"
	if r.cut {
		status = "incomplete"
	}
	if r.reasoning {
		item := object{"type": "reasoning", "id": "rs", "status": "completed", "summary": []object{}}
		if alias == live.Frontier {
			item["encrypted_content"] = standInEncrypted
		} else {
			item["content"] = []object{{"type": "reasoning_text", "text": standInReasoning}}
		}
		add(item, "response.reasoning_text")
	}
	if r.text != "" {
		add(object{"type": "message", "id": "msg", "role": "assistant", "status": status,
			"content": []object{{"type": "output_text", "text": r.text, "annotations": []object{}}}}, "response.output_text")
	}
	for i, name := range r.calls {
		add(object{"type": "function_call", "id": fmt.Sprintf("fc_%d", i), "call_id": callID(i, name), "name": name,
			"arguments": standInArguments, "status": "completed"}, "response.function_call_arguments")
	}
	response := object{"id": "resp", "model": "stand-in", "status": status, "output": items,
		"usage": object{"input_tokens": r.input, "output_tokens": 16, "total_tokens": r.input + 16}}
	if r.cut {
		response["incomplete_details"] = object{"reason": "max_output_tokens"}
	}
	return append(out, object{"type": "response." + status, "response": response})
}

func messagesFrames(r scripted) []object {
	out := []object{{"type": "message_start", "message": object{"id": "msg", "type": "message", "role": "assistant",
		"model": "stand-in", "content": []object{}, "usage": object{"input_tokens": r.input, "output_tokens": 0}}}}
	index := 0
	block := func(start object, deltas ...object) {
		out = append(out, object{"type": "content_block_start", "index": index, "content_block": start})
		for _, d := range deltas {
			out = append(out, object{"type": "content_block_delta", "index": index, "delta": d})
		}
		out = append(out, object{"type": "content_block_stop", "index": index})
		index++
	}
	if r.reasoning {
		block(object{"type": "thinking", "thinking": ""}, object{"type": "thinking_delta", "thinking": standInReasoning})
	}
	if r.text != "" {
		block(object{"type": "text", "text": ""}, object{"type": "text_delta", "text": r.text})
	}
	stop := "end_turn"
	for i, name := range r.calls {
		block(object{"type": "tool_use", "id": callID(i, name), "name": name, "input": object{}},
			object{"type": "input_json_delta", "partial_json": standInArguments})
		stop = "tool_use"
	}
	if r.cut {
		stop = "max_tokens"
	}
	return append(out,
		object{"type": "message_delta", "delta": object{"stop_reason": stop}, "usage": object{"output_tokens": 16}},
		object{"type": "message_stop"})
}

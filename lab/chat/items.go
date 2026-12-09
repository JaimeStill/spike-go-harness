package chat

import (
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

// Item is one item of a thread as the page shows it: an Open Responses item
// in its JSON shape, as web-components' sl-chat-thread reads it, with the
// ID of the session entry that holds it as its id.
type Item map[string]any

// Part is one content part of an [Item].
type Part map[string]any

// threadItems returns the items of entries the page shows, in order: user
// and assistant messages, reasoning, function calls, and their outputs.
func threadItems(entries []session.Entry) []Item {
	out := []Item{}
	for _, e := range entries {
		data, ok := e.Data.(session.Item)
		if !ok {
			continue
		}
		if item := threadItem(e.ID, data.Item); item != nil {
			out = append(out, item)
		}
	}
	return out
}

func threadItem(id string, it protocol.Item) Item {
	switch it := it.(type) {
	case protocol.Message:
		if it.Role != protocol.RoleUser && it.Role != protocol.RoleAssistant {
			return nil
		}
		item := Item{"type": "message", "id": id, "role": string(it.Role), "content": messageParts(it.Content)}
		if it.Role == protocol.RoleAssistant {
			item["status"] = "completed"
		}
		return item
	case protocol.Reasoning:
		content := []Part{}
		for _, p := range it.Content {
			content = append(content, Part{"type": "reasoning_text", "text": p.Text})
		}
		summary := []Part{}
		for _, p := range it.Summary {
			summary = append(summary, Part{"type": "summary_text", "text": p.Text})
		}
		return Item{"type": "reasoning", "id": id, "status": "completed", "content": content, "summary": summary}
	case protocol.FunctionCall:
		return Item{"type": "function_call", "id": id, "status": "completed", "call_id": it.CallID, "name": it.Name, "arguments": it.Arguments}
	case protocol.FunctionCallOutput:
		var output any = it.Output
		if it.OutputParts != nil {
			output = messageParts(it.OutputParts)
		}
		return Item{"type": "function_call_output", "id": id, "call_id": it.CallID, "output": output}
	}
	return nil
}

func messageParts(parts []protocol.ContentPart) []Part {
	out := []Part{}
	for _, p := range parts {
		switch p := p.(type) {
		case protocol.InputText:
			out = append(out, Part{"type": "input_text", "text": p.Text})
		case protocol.OutputText:
			out = append(out, Part{"type": "output_text", "text": p.Text})
		case protocol.Refusal:
			out = append(out, Part{"type": "refusal", "refusal": p.Refusal})
		}
	}
	return out
}

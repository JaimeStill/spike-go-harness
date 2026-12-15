package chat

import (
	"encoding/json"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
)

// Item is one item of a thread as the page shows it: an Open Responses item
// in its JSON shape, as web-components' sl-chat-thread reads it, with the
// ID of the session entry that holds it as its id. An image's image_url and a
// clip's audio_url are where [Routes] serve its bytes, whether or not the store
// still has them, and an output that came with artifacts has an [ArtifactLink] to
// each in its artifacts.
type Item map[string]any

// Part is one content part of an [Item].
type Part map[string]any

// The outcomes of a call that an output's line carries.
const (
	// Ran is a call whose tool ran, or one a handoff made and carried out.
	Ran = "Ran"
	// Refused is a call the policy, or the harness, refused before its tool ran.
	Refused = "Refused"
	// Denied is a call a person denied.
	Denied = "Denied"
)

const deniedCall = "the person denied the call"

const commandTool = "run_command"

func threadItems(url string, entries, branch []session.Entry) []Item {
	outcome := outcomes(branch)
	saved := map[string][]ArtifactLink{}
	for _, a := range artifactsOf(url, branch) {
		saved[a.Entry] = append(saved[a.Entry], ArtifactLink{Name: a.Name, Version: a.Version, Href: a.URL})
	}
	out := []Item{}
	for _, e := range entries {
		data, ok := e.Data.(session.Item)
		if !ok {
			continue
		}
		item := threadItem(url, e.ID, data.Item)
		if item == nil {
			continue
		}
		if o := outcome[e.ID]; o != "" {
			item["outcome"] = o
		}
		if as := saved[e.ID]; len(as) > 0 {
			item["artifacts"] = as
		}
		out = append(out, item)
	}
	return out
}

func outcomes(branch []session.Entry) map[string]string {
	started, handed := map[string]bool{}, map[string]bool{}
	out := map[string]string{}
	for i, e := range branch {
		switch d := e.Data.(type) {
		case session.ToolStart:
			started[d.Entry] = true
		case session.Stop:
			for _, p := range d.Pending {
				delete(started, p.Entry)
			}
			for _, p := range d.Suspended {
				delete(started, p.Entry)
			}
		case session.Response:
			clear(handed)
		case session.Item:
			if call, ok := d.Item.(protocol.FunctionCall); ok {
				handed[call.CallID] = true
			}
			o, ok := d.Item.(protocol.FunctionCallOutput)
			if !ok {
				continue
			}
			switch {
			case d.Answers == "":
				if handed[o.CallID] {
					out[e.ID] = Ran
				}
			case started[d.Answers]:
				out[e.ID] = Ran
			case personDenied(o):
				out[e.ID] = Denied
			case !closed(branch[i+1:]):
				out[e.ID] = Refused
			}
		}
	}
	return out
}

func personDenied(o protocol.FunctionCallOutput) bool {
	var v struct {
		Error string `json:"error"`
	}
	return o.OutputParts == nil && json.Unmarshal([]byte(o.Output), &v) == nil && v.Error == deniedCall
}

func closed(rest []session.Entry) bool {
	for _, e := range rest {
		switch d := e.Data.(type) {
		case session.Item:
			if _, ok := d.Item.(protocol.FunctionCallOutput); !ok {
				return false
			}
		case session.End:
			return d.Outcome == session.Failed || d.Outcome == session.Cancelled
		default:
			return false
		}
	}
	return false
}

func pending(w session.Stop) []Pending {
	out := make([]Pending, 0, len(w.Pending)+len(w.Suspended))
	for _, p := range w.Pending {
		c := shownCall(p.Call, p.Arguments)
		if p.Always != nil {
			c.Always = alwaysLabel(*p.Always)
		}
		c.Entry = p.Entry
		out = append(out, c)
	}
	for _, p := range w.Suspended {
		c := shownCall(p.Call, nil)
		c.Entry = p.Entry
		out = append(out, c)
	}
	return out
}

func shownCall(call protocol.FunctionCall, args []byte) Pending {
	if len(args) == 0 {
		args = []byte(call.Arguments)
	}
	c := Pending{Tool: call.Name, Arguments: string(args)}
	if call.Name != commandTool {
		return c
	}
	var v struct {
		Command     string `json:"command"`
		Description string `json:"description"`
	}
	if json.Unmarshal(args, &v) == nil && v.Command != "" {
		c.Arguments, c.Summary = v.Command, v.Description
	}
	return c
}

func alwaysLabel(rule policy.Rule) string {
	if rule.Argument == "" {
		return "Always allow every " + rule.Tool + " call"
	}
	return "Always allow " + strings.Join(rule.Values, ", ")
}

func threadItem(url, id string, it protocol.Item) Item {
	switch it := it.(type) {
	case protocol.Message:
		if it.Role != protocol.RoleUser && it.Role != protocol.RoleAssistant {
			return nil
		}
		item := Item{"type": "message", "id": id, "role": string(it.Role), "content": messageParts(url, id, it.Content)}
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
			output = messageParts(url, id, it.OutputParts)
		}
		return Item{"type": "function_call_output", "id": id, "call_id": it.CallID, "output": output}
	}
	return nil
}

func messageParts(url, id string, parts []protocol.ContentPart) []Part {
	out := []Part{}
	for i, p := range parts {
		switch p := p.(type) {
		case protocol.InputText:
			out = append(out, Part{"type": "input_text", "text": p.Text})
		case protocol.InputImage:
			part := Part{"type": "input_image", "image_url": partURL(url, id, i)}
			if p.Detail != "" {
				part["detail"] = string(p.Detail)
			}
			out = append(out, part)
		case protocol.InputAudio:
			out = append(out, Part{"type": "go-ai:input_audio", "audio_url": partURL(url, id, i), "format": string(p.Format)})
		case protocol.OutputText:
			out = append(out, Part{"type": "output_text", "text": p.Text})
		case protocol.Refusal:
			out = append(out, Part{"type": "refusal", "refusal": p.Refusal})
		}
	}
	return out
}

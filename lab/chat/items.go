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
// ID of the session entry that holds it as its id.
type Item map[string]any

// Part is one content part of an [Item].
type Part map[string]any

// The outcomes of a call that an output's line carries.
const (
	// Ran is a call whose tool ran.
	Ran = "Ran"
	// Refused is a call the policy, or the harness, refused before its tool ran.
	Refused = "Refused"
	// Denied is a call a person denied.
	Denied = "Denied"
)

// deniedCall is the error of the output agent.Agent.Resume sends a call a
// person denied.
const deniedCall = "the person denied the call"

// commandTool is the toolkit's command tool, whose command and description
// a person decides on.
const commandTool = "run_command"

// threadItems returns the items of entries the page shows, in order: user
// and assistant messages, reasoning, function calls, and their outputs, each
// output with its outcome as branch, the current branch that holds entries,
// tells it.
func threadItems(entries, branch []session.Entry) []Item {
	outcome := outcomes(branch)
	out := []Item{}
	for _, e := range entries {
		data, ok := e.Data.(session.Item)
		if !ok {
			continue
		}
		item := threadItem(e.ID, data.Item)
		if item == nil {
			continue
		}
		if o := outcome[e.ID]; o != "" {
			item["outcome"] = o
		}
		out = append(out, item)
	}
	return out
}

// outcomes returns the outcome of each output in branch that has one, by
// its entry's ID: Ran when its call's tool started since the last Stop that
// lists the call; Denied when it is a person's denial; and otherwise Refused,
// unless the answer closed the call as it failed or was cancelled, which the
// End that follows the outputs it closes says.
func outcomes(branch []session.Entry) map[string]string {
	started := map[string]bool{}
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
		case session.Item:
			o, ok := d.Item.(protocol.FunctionCallOutput)
			if !ok || d.Answers == "" {
				continue
			}
			switch {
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

// personDenied reports whether o is the output of a call a person denied.
func personDenied(o protocol.FunctionCallOutput) bool {
	var v struct {
		Error string `json:"error"`
	}
	return o.OutputParts == nil && json.Unmarshal([]byte(o.Output), &v) == nil && v.Error == deniedCall
}

// closed reports whether the entries after an output are only other outputs
// and then the End of an answer that failed or was cancelled, which closed
// the calls they answer.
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

// pending returns the calls of w as the page shows them, each command call
// marked when network is true, as its answer has the network.
func pending(w session.Stop, network bool) []Pending {
	out := make([]Pending, 0, len(w.Pending)+len(w.Suspended))
	for _, p := range w.Pending {
		c := shownCall(p.Call, p.Arguments, network)
		if p.Always != nil {
			c.Always = alwaysLabel(*p.Always)
		}
		c.Entry = p.Entry
		out = append(out, c)
	}
	for _, p := range w.Suspended {
		c := shownCall(p.Call, nil, network)
		c.Entry = p.Entry
		out = append(out, c)
	}
	return out
}

// shownCall returns call as a person decides on it, with args, its
// arguments after its tool's Normalize, in place of the model's when given.
func shownCall(call protocol.FunctionCall, args []byte, network bool) Pending {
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
	c.Network = network
	return c
}

// alwaysLabel names what rule allows from then on: every call of its tool,
// or the calls with its argument's values.
func alwaysLabel(rule policy.Rule) string {
	if rule.Argument == "" {
		return "Always allow every " + rule.Tool + " call"
	}
	return "Always allow " + strings.Join(rule.Values, ", ")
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

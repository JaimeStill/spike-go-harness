package agent

import (
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func (c *cycle) takeUp(branch []session.Entry) {
	if c.forced() {
		c.final = finalOn(branch, c.agent.FinalTool)
	}
	response, replied := lastReply(branch)
	c.lastCall = response.Call
	c.complete = (replied || c.final != nil) && len(c.in.Session.Unanswered()) == 0
}

func lastReply(branch []session.Entry) (session.Response, bool) {
	for _, e := range slices.Backward(branch) {
		switch data := e.Data.(type) {
		case session.Begin, session.End:
		case session.Response:
			return data, true
		default:
			return session.Response{}, false
		}
	}
	return session.Response{}, false
}

func finalOn(branch []session.Entry, name string) *ToolResult {
	var final *ToolResult
	var calls answering
	for _, e := range branch {
		switch data := e.Data.(type) {
		case session.ToolStart:
			calls.started = data.Entry
		case session.Response, session.Stop, session.End:
			final = nil
		case session.Item:
			out, ok := data.Item.(protocol.FunctionCallOutput)
			if !ok {
				final = nil
				calls.add(e.ID, data.Item)
				continue
			}
			fc, ok := calls.answer(out.CallID)
			if ok && final == nil && out.Output == "" && fc.Name == name {
				final = &ToolResult{Call: fc, Output: out}
			}
		}
	}
	return final
}

type answering struct {
	made     map[string]protocol.FunctionCall
	open     []string
	started  string
	answered bool
}

func (a *answering) add(entry string, item protocol.Item) {
	if a.answered || a.made == nil {
		*a = answering{made: map[string]protocol.FunctionCall{}}
	}
	if fc, ok := item.(protocol.FunctionCall); ok {
		a.made[entry] = fc
		a.open = append(a.open, entry)
	}
}

func (a *answering) answer(id string) (protocol.FunctionCall, bool) {
	entry := a.started
	if fc, ok := a.made[entry]; !ok || fc.CallID != id {
		i := slices.IndexFunc(a.open, func(entry string) bool { return a.made[entry].CallID == id })
		if i < 0 {
			return protocol.FunctionCall{}, false
		}
		entry = a.open[i]
	}
	a.open = slices.DeleteFunc(a.open, func(open string) bool { return open == entry })
	a.started, a.answered = "", true
	return a.made[entry], true
}

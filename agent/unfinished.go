package agent

import (
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func (c *cycle) takeUp(branch []session.Entry) {
	last := branch[len(branch)-1].Data
	if _, calledModel := last.(session.Begin); calledModel {
		return
	}
	if c.forced() {
		c.final = finalOn(branch, c.agent.FinalTool)
	}
	response, replied := last.(session.Response)
	c.lastCall = response.Call
	c.complete = (replied || c.final != nil) && len(c.in.Session.Unanswered()) == 0
}

func finalOn(branch []session.Entry, name string) *ToolResult {
	var final *ToolResult
	var started protocol.FunctionCall
	calls := map[string]protocol.FunctionCall{}
	for _, e := range branch {
		ran := started
		started = protocol.FunctionCall{}
		switch data := e.Data.(type) {
		case session.ToolStart:
			started = calls[data.Entry]
		case session.Response, session.Stop, session.End:
			final = nil
		case session.Item:
			switch item := data.Item.(type) {
			case protocol.FunctionCallOutput:
				if final == nil && ran.Name == name && ran.CallID == item.CallID && item.Output == "" {
					final = &ToolResult{Call: ran, Output: item}
				}
			case protocol.FunctionCall:
				calls[e.ID], final = item, nil
			default:
				final = nil
			}
		}
	}
	return final
}

package agent

import (
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func (c *cycle) takeUp(branch []session.Entry) {
	for len(branch) > 1 && besideAnswer(branch[len(branch)-1].Data) {
		branch = branch[:len(branch)-1]
	}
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

func besideAnswer(d session.Data) bool {
	switch d.(type) {
	case session.Usage, session.Clearing, session.Checkpoint, session.Pin:
		return true
	}
	return false
}

func finalOn(branch []session.Entry, name string) *ToolResult {
	var final *ToolResult
	var started string
	cutOff := map[string]bool{}
	calls := map[string]protocol.FunctionCall{}
	for _, e := range branch {
		ran := started
		started = ""
		switch data := e.Data.(type) {
		case session.ToolStart:
			started, cutOff[data.Entry] = data.Entry, false
		case session.Begin:
			for entry := range cutOff {
				cutOff[entry] = true
			}
		case session.Stop:
			final = nil
			for _, waits := range data.Pending {
				delete(cutOff, waits.Entry)
			}
			for _, waits := range data.Suspended {
				delete(cutOff, waits.Entry)
			}
		case session.Response, session.End:
			final = nil
		case session.Item:
			switch item := data.Item.(type) {
			case protocol.FunctionCallOutput:
				if cutOff[data.Answers] {
					ran = data.Answers
				}
				fc := calls[ran]
				answers := data.Answers == ran || data.Answers == "" && item.CallID == fc.CallID
				if final == nil && fc.Name == name && answers && item.Output == "" {
					final = &ToolResult{Entry: ran, Call: fc, Output: item}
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

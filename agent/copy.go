package agent

import (
	"slices"

	"github.com/standards-lab/go-ai/protocol"
)

func copyEvent(e Event) Event {
	switch e := e.(type) {
	case ModelEvent:
		e.Event = copyModelEvent(e.Event)
		return e
	case ToolResult:
		return copyToolResult(e)
	case TaskEnd:
		e.Items = copyItems(e.Items)
		return e
	case TurnEnd:
		e.Turn.Input = copyItems(e.Turn.Input)
		e.Turn.Output = copyItems(e.Turn.Output)
		e.Turn.ToolOutputs = slices.Clone(e.Turn.ToolOutputs)
		for i := range e.Turn.ToolOutputs {
			e.Turn.ToolOutputs[i].OutputParts = copyParts(e.Turn.ToolOutputs[i].OutputParts)
		}
		e.Turn.Pending = copyPending(e.Turn.Pending)
		e.Turn.Suspended = slices.Clone(e.Turn.Suspended)
		return e
	case AnswerEnd:
		e.Result.Response = copyResponse(e.Result.Response)
		if e.Result.Final != nil {
			e.Result.Final = new(copyToolResult(*e.Result.Final))
		}
		e.Result.Pending = copyPending(e.Result.Pending)
		e.Result.Suspended = slices.Clone(e.Result.Suspended)
		e.Result.Ended = copyItems(e.Result.Ended)
		return e
	}
	return e
}

func copyToolResult(r ToolResult) ToolResult {
	r.Output.OutputParts = copyParts(r.Output.OutputParts)
	return r
}

func copyModelEvent(e protocol.Event) protocol.Event {
	switch e := e.(type) {
	case protocol.ResponseCreated:
		e.Response = copyResponse(e.Response)
		return e
	case protocol.ResponseCompleted:
		e.Response = copyResponse(e.Response)
		return e
	case protocol.ResponseIncomplete:
		e.Response = copyResponse(e.Response)
		return e
	case protocol.ResponseFailed:
		e.Response = copyResponse(e.Response)
		return e
	case protocol.OutputItemAdded:
		e.Item = copyItem(e.Item)
		return e
	case protocol.OutputItemDone:
		e.Item = copyItem(e.Item)
		return e
	}
	return e
}

func copyResponse(r *protocol.Response) *protocol.Response {
	if r == nil {
		return nil
	}
	c := *r
	c.Output = copyItems(r.Output)
	if r.IncompleteDetails != nil {
		details := *r.IncompleteDetails
		c.IncompleteDetails = &details
	}
	if r.Error != nil {
		failure := *r.Error
		c.Error = &failure
	}
	return &c
}

func copyPending(pending []Pending) []Pending {
	c := slices.Clone(pending)
	for i := range c {
		c[i].Arguments = slices.Clone(c[i].Arguments)
		if c[i].Always != nil {
			always := *c[i].Always
			always.Values = slices.Clone(always.Values)
			c[i].Always = &always
		}
	}
	return c
}

func copyItems(items []protocol.Item) []protocol.Item {
	c := slices.Clone(items)
	for i := range c {
		c[i] = copyItem(c[i])
	}
	return c
}

func copyItem(item protocol.Item) protocol.Item {
	switch item := item.(type) {
	case protocol.Message:
		item.Content = copyParts(item.Content)
		return item
	case protocol.FunctionCallOutput:
		item.OutputParts = copyParts(item.OutputParts)
		return item
	case protocol.Reasoning:
		item.Content = slices.Clone(item.Content)
		item.Summary = slices.Clone(item.Summary)
		return item
	}
	return item
}

func copyParts(parts []protocol.ContentPart) []protocol.ContentPart {
	c := slices.Clone(parts)
	for i := range c {
		if audio, ok := c[i].(protocol.InputAudio); ok {
			audio.Data = slices.Clone(audio.Data)
			c[i] = audio
		}
	}
	return c
}

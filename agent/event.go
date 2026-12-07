package agent

import "github.com/standards-lab/go-ai/protocol"

// Event is one event of an answer: a ModelEvent, ToolCall, ToolResult, TurnEnd, or AnswerEnd. The
// set is closed: the event types are this package's, and an event is one of them by value. An
// event is the host's own copy: changing it changes neither the answer nor a later event.
type Event interface {
	event()
}

// ModelEvent is one streamed event of a model call, such as a protocol.OutputTextDelta of the
// answer's text.
type ModelEvent struct {
	// Call is the model call's place in its answer, from 1.
	Call int
	// Event is the streamed event.
	Event protocol.Event
}

func (ModelEvent) event() {}

// ToolCall is a function call the model made, before its policy check. A call Agent.Resume decides
// has none.
type ToolCall struct {
	// Call is the function call as its Turn holds it.
	Call protocol.FunctionCall
}

func (ToolCall) event() {}

// ToolResult is a function call and its output, once its tool has run or the call is refused or
// denied. A call awaiting a decision and a suspended call have none.
type ToolResult struct {
	// Call is the function call.
	Call protocol.FunctionCall
	// Output is the output the model reads.
	Output protocol.FunctionCallOutput
}

func (ToolResult) event() {}

// TurnEnd is a completed turn, once its tools have run and before the next model call.
type TurnEnd struct {
	// Turn is the completed turn.
	Turn Turn
}

func (TurnEnd) event() {}

// AnswerEnd is the last event of an answer that doesn't fail, and nothing follows it. By then
// nothing of the answer runs.
type AnswerEnd struct {
	// Result is how the answer ended.
	Result Result
}

func (AnswerEnd) event() {}

package agent

import (
	"slices"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

// Turn is one completed model call of an answer, with what came of the tool calls it made. The session
// holds all of it by the time it is yielded, stored step by step as Agent.Run describes. The turn
// of the calls an answer settled, those Agent.Resume decided and those an unfinished session left open,
// has no model call: its Call is 0, and it holds only ToolOutputs, Pending, and Suspended.
type Turn struct {
	// Call is the model call's place in its answer, from 1.
	Call int
	// Input holds the items stored ahead of the call, in the order they were stored: those of the
	// background tasks that ended since the last call began, in the order they ended, then
	// Answer.Input on the answer's first call, then those each model-call hook returned, in
	// Agent.Hooks' order.
	Input []protocol.Item
	// Output holds the model's output items, in order. A function call whose arguments aren't JSON
	// holds them as a JSON string.
	Output []protocol.Item
	// ToolOutputs holds an output for each of the turn's function calls that ran or was collected, refused,
	// denied, or found interrupted, in the calls' order.
	ToolOutputs []protocol.FunctionCallOutput
	// Pending holds the turn's function calls the policy asks a person to decide, in order.
	Pending []session.Pending
	// Suspended holds the turn's function calls whose tools suspended them, in order.
	Suspended []session.Suspended
	// Usage counts the tokens of the call's completed reply alone. What the replies before a Repeat
	// used is unknown, and isn't counted.
	Usage protocol.Usage
	// Model is the model that answered, as the endpoint reports it, or the name the request gave when it
	// reports none.
	Model string
	// Took is how long the model call took, from its first request to its completed reply's end:
	// its repeats and the host's handling of the events yielded meanwhile are counted, and the
	// tools' runs are not.
	Took time.Duration
}

func (t Turn) stopped() bool {
	return len(t.Pending) > 0 || len(t.Suspended) > 0
}

func (t Turn) replied() bool {
	return t.Call > 0 && !slices.ContainsFunc(t.Output, func(item protocol.Item) bool {
		_, ok := item.(protocol.FunctionCall)
		return ok
	})
}

func itemData(items []protocol.Item) []session.Data {
	data := make([]session.Data, len(items))
	for i, item := range items {
		data[i] = session.Item{Item: item}
	}
	return data
}

func givenData(items []protocol.Item) []session.Data {
	data := make([]session.Data, len(items))
	for i, item := range items {
		data[i] = session.Item{Item: item, Input: true}
	}
	return data
}

// Result is how an answer ended: with the model's answer, with a successful call of Agent.FinalTool,
// stopped at asked or suspended calls, or, when it is empty, with nothing to call the model for.
type Result struct {
	// Response is the last model call's response; nil when the answer called no model: it ended at the
	// calls it settled, Agent.Await's had nothing to deliver, or the session was unfinished with nothing
	// left to do, and there was no new input. The session then holds the last reply.
	Response *protocol.Response
	// Final is the call of Agent.FinalTool that ended the answer, and its output: the last turn's
	// first that succeeded, in an unfinished session perhaps before this answer. It is nil when the
	// answer ended otherwise.
	Final *ToolResult
	// Pending holds the last turn's calls awaiting a decision, in order; empty unless the answer stopped
	// at one.
	Pending []session.Pending
	// Suspended holds the last turn's suspended calls, in order; empty unless the answer stopped at
	// one.
	Suspended []session.Suspended
	// Ended holds the items of the background tasks that ended after the last model call began, in
	// the order they ended, when the answer stopped at an asked or suspended call or ended with
	// Final; when the answer called no model, those of every task it ran. The session
	// doesn't hold them: the host delivers them as the Answer.Input of the answer that goes on from
	// this one.
	Ended []protocol.Item
}

func (r Result) outcome() session.Outcome {
	if len(r.Pending) > 0 || len(r.Suspended) > 0 {
		return session.Stopped
	}
	return session.Finished
}

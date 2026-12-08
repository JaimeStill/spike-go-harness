package agent

import (
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

// Turn is one completed model call of an answer, with what came of the tool calls it made. The turn
// of the calls an answer settled, those Agent.Resume decided and those an unfinished session left open,
// has no model call: its Call is 0, and it holds only ToolOutputs, Pending, and Suspended.
type Turn struct {
	// Call is the model call's place in its answer, from 1.
	Call int
	// Input holds the items stored ahead of the call, in one append: those of the background tasks
	// that ended since the last call began, in the order they ended, then Answer.Input on the
	// answer's first call, then those Answer.Before added.
	Input []protocol.Item
	// Output holds the model's output items, in order. A function call whose arguments aren't JSON
	// holds them as a JSON string.
	Output []protocol.Item
	// ToolOutputs holds an output for each of the turn's function calls that ran or was refused, denied,
	// or found interrupted, in the calls' order, except that an interrupted call comes ahead of the
	// others with its call id.
	ToolOutputs []protocol.FunctionCallOutput
	// Pending holds the turn's function calls the policy asks a person to decide, in order.
	Pending []session.Pending
	// Suspended holds the turn's function calls whose tools suspended them, in order.
	Suspended []protocol.FunctionCall
	// Usage counts the tokens of the call's completed reply alone. What the replies before a Repeat
	// used is unknown, and isn't counted.
	Usage protocol.Usage
	// Model is the model that answered, as the endpoint reports it.
	Model string
	// Took is how long the model call took, from its first request to its completed reply's end:
	// its repeats and the host's handling of the events yielded meanwhile are counted, and the
	// tools' runs are not.
	Took time.Duration
}

func (t Turn) data() []session.Data {
	data := itemData(t.Output)
	if t.Call > 0 {
		data = append(data, session.Response{Call: t.Call, Model: t.Model, Usage: t.Usage, Took: t.Took})
	}
	for _, out := range t.ToolOutputs {
		data = append(data, session.Item{Item: out})
	}
	if t.stopped() {
		data = append(data, t.waiting())
	}
	return data
}

func (t Turn) stopped() bool {
	return len(t.Pending) > 0 || len(t.Suspended) > 0
}

func (t Turn) waiting() session.Stop {
	return session.Stop{Pending: t.Pending, Suspended: t.Suspended}
}

func itemData(items []protocol.Item) []session.Data {
	data := make([]session.Data, len(items))
	for i, item := range items {
		data[i] = session.Item{Item: item}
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
	Suspended []protocol.FunctionCall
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

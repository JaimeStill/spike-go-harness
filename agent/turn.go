package agent

import (
	"encoding/json/jsontext"
	"time"

	"github.com/standards-lab/go-ai/protocol"
)

// Turn is one completed model call of an answer: the items added to the input before it, its
// output items, the outputs of the tools it called that ran or were refused, the calls awaiting a
// decision, its usage, the model that served it, and how long the call took.
type Turn struct {
	// Call is the model call's place in its answer, from 1.
	Call int
	// Input holds the items Answer.Before added ahead of the call, in order.
	Input []protocol.Item
	// Output holds the model's output items, in order. A function call whose arguments aren't JSON
	// holds them as a JSON string, so the session can be sent again.
	Output []protocol.Item
	// ToolOutputs holds an output for each function call in Output that ran or was refused, in the
	// calls' order.
	ToolOutputs []protocol.FunctionCallOutput
	// Pending holds the function calls in Output the policy asks a person to decide, in order.
	Pending []Pending
	// Usage counts the call's tokens.
	Usage protocol.Usage
	// Model is the model that answered, as the endpoint reports it.
	Model string
	// Took is how long the model call took, from its request to its stream's end: the host's
	// handling of the call's ModelEvents is counted, and the tools' runs are not.
	Took time.Duration
}

// Items returns the turn's items in the order a session holds them: Input, then Output, then
// ToolOutputs. A pending call has no output among them.
func (t Turn) Items() []protocol.Item {
	items := make([]protocol.Item, 0, len(t.Input)+len(t.Output)+len(t.ToolOutputs))
	items = append(items, t.Input...)
	items = append(items, t.Output...)
	for _, o := range t.ToolOutputs {
		items = append(items, o)
	}
	return items
}

// Pending is a function call the policy asks a person to decide: the call as the model made it,
// its arguments after its tool's Normalize, and its value of its tool's permission key.
type Pending struct {
	// Call is the function call as the model made it.
	Call protocol.FunctionCall
	// Arguments is the call's JSON object of arguments, after its tool's Normalize.
	Arguments jsontext.Value
	// Value is the call's value of its tool's permission key, as policy.Call.Value returns it;
	// empty when the tool declares no key or the call doesn't name it.
	Value string
}

// Result is how an answer ended: the last model call's response, and the calls awaiting a decision
// when the answer stopped for them.
type Result struct {
	// Response is the last model call's response.
	Response *protocol.Response
	// Pending holds the last model call's calls awaiting a decision, in order; empty when the
	// model answered.
	Pending []Pending
}

// Unanswered returns the function calls in items that no output answers, in the order items hold
// them. An output answers the latest call before it with its call id that no output answered yet,
// so a call whose id the model reuses after an answered call of the same id is unanswered.
func Unanswered(items []protocol.Item) []protocol.FunctionCall {
	var calls []protocol.FunctionCall
	answered := map[int]bool{}
	open := map[string][]int{}
	for _, item := range items {
		switch v := item.(type) {
		case protocol.FunctionCall:
			open[v.CallID] = append(open[v.CallID], len(calls))
			calls = append(calls, v)
		case protocol.FunctionCallOutput:
			if waiting := open[v.CallID]; len(waiting) > 0 {
				answered[waiting[len(waiting)-1]] = true
				open[v.CallID] = waiting[:len(waiting)-1]
			}
		}
	}
	out := make([]protocol.FunctionCall, 0, len(calls)-len(answered))
	for i, fc := range calls {
		if !answered[i] {
			out = append(out, fc)
		}
	}
	return out
}

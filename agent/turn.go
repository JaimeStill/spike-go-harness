package agent

import (
	"encoding/json/jsontext"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
)

// Turn is one completed model call of an answer: the items added to the input before it, its
// output items, the outputs of the tools it called that ran or were refused, the calls awaiting a
// decision, the suspended calls, its usage, the model that served it, and how long the call took.
// The turn of the calls Agent.Resume decided has no model call: its Call is 0, and it holds only
// ToolOutputs and Suspended.
type Turn struct {
	// Call is the model call's place in its answer, from 1, or 0 for the calls Agent.Resume decided.
	Call int
	// Input holds the items added ahead of the call: those of the background tasks that ended since
	// the last call began, in the order they ended, then those Answer.Before added.
	Input []protocol.Item
	// Output holds the model's output items, in order. A function call whose arguments aren't JSON
	// holds them as a JSON string, so the session can be sent again.
	Output []protocol.Item
	// ToolOutputs holds an output for each of the turn's function calls that ran or was refused or
	// denied, in the calls' order.
	ToolOutputs []protocol.FunctionCallOutput
	// Pending holds the function calls in Output the policy asks a person to decide, in order.
	Pending []Pending
	// Suspended holds the turn's function calls whose tools suspended them, in order.
	Suspended []protocol.FunctionCall
	// Usage counts the call's tokens.
	Usage protocol.Usage
	// Model is the model that answered, as the endpoint reports it.
	Model string
	// Took is how long the model call took, from its request to its stream's end: the host's
	// handling of the events yielded meanwhile is counted, and the tools' runs are not.
	Took time.Duration
}

// Items returns the turn's items in the order a session holds them: Input, then Output, then
// ToolOutputs. A pending or suspended call has no output among them.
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
// its arguments after its tool's Normalize, its value of its tool's permission key, and the rule
// that approving it for good adds.
type Pending struct {
	// Call is the function call as the model made it.
	Call protocol.FunctionCall
	// Arguments is the call's JSON object of arguments, after its tool's Normalize.
	Arguments jsontext.Value
	// Value is the call's value of its tool's permission key, as policy.Call.Value returns it;
	// empty when the tool declares no key or the call doesn't name it.
	Value string
	// Always is the rule "always" adds, as policy.Always returns it for the call; nil when the call
	// omits its tool's permission key. The host adds it to its own rules before it resumes.
	Always *policy.Rule
}

// Result is how an answer ended: the last model call's response, and, when the answer stopped for
// them, the calls awaiting a decision and the suspended calls, with the items of the background
// tasks it stopped before delivering.
type Result struct {
	// Response is the last model call's response; nil when Agent.Resume's or Agent.Await's answer
	// ended before calling the model.
	Response *protocol.Response
	// Pending holds the last model call's calls awaiting a decision, in order; empty when the
	// model answered.
	Pending []Pending
	// Suspended holds the last turn's suspended calls, in order; empty when the model answered.
	Suspended []protocol.FunctionCall
	// Ended holds the items of the background tasks that ended after the last model call began, in
	// the order they ended, when the answer stopped at an asked or suspended call. No turn holds
	// them: the host delivers them once the session goes on, such as through Answer.Before.
	Ended []protocol.Item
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

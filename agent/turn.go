package agent

import (
	"encoding/json/jsontext"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
)

// Turn is one completed model call of an answer, with what came of the tool calls it made. The turn
// of the calls Agent.Resume decided has no model call: its Call is 0, and it holds only ToolOutputs
// and Suspended.
type Turn struct {
	// Call is the model call's place in its answer, from 1.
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
	// Usage counts the tokens of the call's completed reply alone. What the replies before a Repeat
	// used is unknown, and isn't counted.
	Usage protocol.Usage
	// Model is the model that answered, as the endpoint reports it.
	Model string
	// Took is how long the model call took, from its first request to its completed reply's end: its
	// repeats and the host's handling of the events yielded meanwhile are counted, and the tools' runs
	// are not.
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

// Pending is a function call the policy asks a person to decide.
type Pending struct {
	// Call is the function call as the model made it.
	Call protocol.FunctionCall
	// Arguments is the call's JSON object of arguments, after its tool's Normalize.
	Arguments jsontext.Value
	// Value is the call's value of its tool's permission key, as policy.Call.Value returns it;
	// empty when the tool declares no key or the call doesn't name it.
	Value string
	// Always is the rule that approving the call for good adds, as policy.Always returns it; nil when
	// it gives none. The host adds it to its own rules before it resumes.
	Always *policy.Rule
}

// Result is how an answer ended: with the model's answer, with a successful call of Agent.FinalTool,
// or stopped at asked or suspended calls.
type Result struct {
	// Response is the last model call's response; nil when Agent.Resume's or Agent.Await's answer
	// ended before calling the model.
	Response *protocol.Response
	// Final is the call of Agent.FinalTool that ended the answer, and its output: the last turn's
	// first that succeeded. It is nil when the answer ended otherwise, even if it stopped in a turn
	// where such a call succeeded.
	Final *ToolResult
	// Pending holds the last model call's calls awaiting a decision, in order; empty unless the
	// answer stopped at one.
	Pending []Pending
	// Suspended holds the last turn's suspended calls, in order; empty unless the answer stopped at
	// one.
	Suspended []protocol.FunctionCall
	// Ended holds the items of the background tasks that ended after the last model call began, in
	// the order they ended, when the answer stopped at an asked or suspended call or ended with
	// Final; when Agent.Resume's answer called no model, those of every task it ran. No turn holds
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

package policy

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/JaimeStill/spike-go-harness/tool"
)

// Effect is what a policy decides for a tool call: Allow runs it, Deny sends the model an error
// output in place of running it, and Ask stops the answer until a person decides it.
type Effect string

const (
	// Allow runs the call.
	Allow Effect = "allow"
	// Deny refuses the call, sending the model an error output.
	Deny Effect = "deny"
	// Ask stops the answer until a person approves or denies the call.
	Ask Effect = "ask"
)

// Valid reports whether e is Allow, Deny, or Ask.
func (e Effect) Valid() bool {
	return e == Allow || e == Deny || e == Ask
}

// Call is a tool call as a Policy sees it: the tool's name, its permission key, the call's
// arguments after the tool's Normalize, and what the tool declares about its calls.
type Call struct {
	// Tool names the called tool.
	Tool string
	// Key is the tool's permission key, the argument whose value names what the call reaches;
	// empty when the tool declares none.
	Key string
	// Arguments is the call's JSON object of arguments, after the tool's Normalize.
	Arguments jsontext.Value
	// Facts are what the tool declares, when its source is trusted; ScratchOnly is set only when
	// the call has a scratch directory.
	Facts tool.Facts
	// Hints are what the tool declares, when its source is untrusted.
	Hints tool.Facts
}

// Value returns the call's value of the argument named name: a JSON string's text, or any other
// JSON value's compact text; ok is false when the arguments have no such argument.
func (c Call) Value(name string) (value string, ok bool) {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(c.Arguments, &fields); err != nil {
		return "", false
	}
	v, ok := fields[name]
	if !ok {
		return "", false
	}
	if v.Kind() == jsontext.KindString {
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			return s, true
		}
	}
	if err := v.Compact(); err != nil {
		return "", false
	}
	return string(v), true
}

// Policy decides each tool call's effect. An agent consults it for every call the model makes, and
// again for each approved call when an answer resumes, so a deny added since the stop wins.
type Policy interface {
	// Decide returns the call's effect. An error it returns ends the answer.
	Decide(ctx context.Context, call Call) (Effect, error)
}

// Func is a function that is a Policy.
type Func func(ctx context.Context, call Call) (Effect, error)

// Decide returns f(ctx, call).
func (f Func) Decide(ctx context.Context, call Call) (Effect, error) {
	return f(ctx, call)
}

// Default returns the effect of a call that no rule decides, from the call's Facts alone: Allow
// when they declare it read-only or confined to scratch, and Ask otherwise. Facts that declare a
// call both read-only and destructive contradict each other, so the call is asked. Hints allow
// nothing.
func Default(call Call) Effect {
	facts := call.Facts
	if facts.ReadOnly && facts.Destructive {
		return Ask
	}
	if facts.ReadOnly || facts.ScratchOnly {
		return Allow
	}
	return Ask
}

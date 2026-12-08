package session

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/store"
)

// Unanswered returns the function calls in items that no output answers, in the order items hold
// them. An output answers the latest call before it with its call id that no output answered yet,
// so a call whose id the model reuses after an answered call of the same id is unanswered.
//
// Items alone can't tell which of two calls that share an id in one turn an output answers; a branch's
// entries can, so Session.Unanswered is the one to ask of a session.
func Unanswered(items []protocol.Item) []protocol.FunctionCall {
	calls := []protocol.FunctionCall{}
	for _, item := range items {
		switch item := item.(type) {
		case protocol.FunctionCall:
			calls = append(calls, item)
		case protocol.FunctionCallOutput:
			for i, c := range slices.Backward(calls) {
				if c.CallID == item.CallID {
					calls = slices.Delete(calls, i, i+1)
					break
				}
			}
		}
	}
	return calls
}

// CallState is how far a function call with no output got: NeverStarted, CutOff, or Waiting. The last
// entry about the call on its branch decides it.
type CallState string

const (
	// NeverStarted is the state of a call that no ToolStart names and no Stop lists: its tool never ran.
	NeverStarted CallState = "never started"
	// CutOff is the state of a call whose last entry is a ToolStart: its tool may be running still, or
	// have run in part or whole.
	CutOff CallState = "cut off"
	// Waiting is the state of a call whose last entry is a Stop that lists it: it awaits a decision.
	Waiting CallState = "waiting"
)

// OpenCall is a function call that no output answers, as Session.Unanswered returns it.
type OpenCall struct {
	// Entry is the ID of the call's entry, by which a ToolStart, a Stop, and an output's Item name the
	// call. It tells apart calls that share a call id, or are alike in everything.
	Entry string
	// Call is the function call as the model made it.
	Call protocol.FunctionCall
	// State is how far the call got.
	State CallState
	// Arguments is the call's JSON object of arguments, after its tool's Normalize, as the last entry to
	// store them has it: a ToolStart, or a Stop that lists the call as pending. A Stop that lists it as
	// suspended stores none, and leaves them as they were. Nil when none are stored.
	Arguments jsontext.Value
	// RunKey is the RunKey of the call's last ToolStart since the last Stop that lists it; empty when
	// Starts is 0.
	RunKey string
	// Starts counts the call's ToolStarts since the last Stop that lists it, or all of them when none
	// does. It is 0 unless State is CutOff.
	Starts int
}

func (c OpenCall) clone() OpenCall {
	c.Arguments = slices.Clone(c.Arguments)
	return c
}

type turnCall struct {
	OpenCall
	pending  *Pending
	started  store.Position
	answered bool
}

type turnCalls []turnCall

func callsOn(path []Entry) (turnCalls, error) {
	var calls turnCalls
	for _, e := range path {
		var err error
		if calls, err = calls.after(e); err != nil {
			return nil, err
		}
	}
	return calls, nil
}

func (t turnCalls) after(e Entry) (turnCalls, error) {
	switch data := e.Data.(type) {
	case Item:
		switch item := data.Item.(type) {
		case protocol.FunctionCall:
			return append(t.open(), turnCall{Entry: e.ID, Call: item, State: NeverStarted}), nil
		case protocol.FunctionCallOutput:
			if data.Answers != "" {
				return t.outputOf(data.Answers, item.CallID)
			}
			return t.output(item.CallID), nil
		}
	case ToolStart:
		return t.start(data, e.Position)
	case Stop:
		if data.unnamed() {
			return t.stop1(data), nil
		}
		return t.stop(data)
	}
	return t, nil
}

func (t turnCalls) open() turnCalls {
	var open turnCalls
	for _, c := range t {
		if !c.answered {
			open = append(open, c)
		}
	}
	return open
}

func (t turnCalls) named(entry string) (int, error) {
	i := slices.IndexFunc(t, func(c turnCall) bool { return c.Entry == entry && !c.answered })
	if i < 0 {
		return 0, fmt.Errorf("it names entry %q, which isn't a call with no output on its path", entry)
	}
	return i, nil
}

func (t turnCalls) outputOf(entry, id string) (turnCalls, error) {
	i, err := t.named(entry)
	if err != nil {
		return nil, fmt.Errorf("an output: %w", err)
	}
	if called := t[i].Call.CallID; called != id {
		return nil, fmt.Errorf("an output has the call id %q, and the call it names, entry %q, has %q", id, entry, called)
	}
	return slices.Delete(slices.Clone(t), i, i+1), nil
}

func (t turnCalls) output(id string) turnCalls {
	calls, running := slices.Clone(t), -1
	for i, c := range calls {
		if c.State == CutOff && c.Call.CallID == id && (running < 0 || c.started > calls[running].started) {
			running = i
		}
	}
	if running >= 0 {
		return slices.Delete(calls, running, running+1)
	}
	calls.answer(id, nil)
	return calls
}

func (t turnCalls) answer(id string, except []int) bool {
	found := -1
	for i, c := range t {
		if c.answered || c.State == CutOff || c.Call.CallID != id || slices.Contains(except, i) {
			continue
		}
		if c.State == Waiting {
			found = i
			break
		}
		if found < 0 {
			found = i
		}
	}
	if found < 0 {
		return false
	}
	t[found].answered = true
	return true
}

func (t turnCalls) start(s ToolStart, at store.Position) (turnCalls, error) {
	i, err := t.named(s.Entry)
	if err != nil {
		return nil, fmt.Errorf("a tool start: %w", err)
	}
	calls := slices.Clone(t)
	c := &calls[i]
	c.State, c.Arguments, c.RunKey, c.pending, c.started = CutOff, s.Arguments, s.RunKey, nil, at
	c.Starts++
	return calls, nil
}

func (t turnCalls) stop(s Stop) (turnCalls, error) {
	calls := slices.Clone(t)
	list := func(entry string, call protocol.FunctionCall, pending *Pending) error {
		i, err := calls.named(entry)
		if err != nil {
			return fmt.Errorf("a stop: %w", err)
		}
		if calls[i].Call != call {
			return fmt.Errorf("a stop lists a call that differs from the one at the entry it names, %q", entry)
		}
		calls[i].wait(pending)
		return nil
	}
	for _, p := range s.Pending {
		if err := list(p.Entry, p.Call, &p); err != nil {
			return nil, err
		}
	}
	for _, c := range s.Suspended {
		if err := list(c.Entry, c.Call, nil); err != nil {
			return nil, err
		}
	}
	return calls, nil
}

func (t turnCalls) stop1(s Stop) turnCalls {
	calls := slices.Clone(t)
	var listed []int
	var as []*Pending
	list := func(call protocol.FunctionCall, pending *Pending) {
		i := calls.find(call, listed)
		if i < 0 {
			return
		}
		if pending != nil {
			pending.Entry = calls[i].Entry
		}
		listed, as = append(listed, i), append(as, pending)
	}
	for _, p := range s.Pending {
		list(p.Call, &p)
	}
	for _, c := range s.Suspended {
		list(c.Call, nil)
	}
	for n, i := range listed {
		if !calls[i].answered || calls.answer(calls[i].Call.CallID, listed) {
			calls[i].wait(as[n])
		}
	}
	return calls.open()
}

func (c *turnCall) wait(pending *Pending) {
	c.State, c.RunKey, c.Starts, c.pending, c.answered = Waiting, "", 0, pending, false
	if pending != nil {
		c.Arguments = pending.Arguments
	}
}

func (t turnCalls) find(call protocol.FunctionCall, except []int) int {
	found := -1
	for i, c := range t {
		if c.Call != call || slices.Contains(except, i) {
			continue
		}
		if !c.answered {
			return i
		}
		if found < 0 {
			found = i
		}
	}
	return found
}

func (t turnCalls) waiting() Stop {
	var s Stop
	for _, c := range t.open() {
		switch {
		case c.State != Waiting:
		case c.pending != nil:
			s.Pending = append(s.Pending, c.pending.Clone())
		default:
			s.Suspended = append(s.Suspended, Suspended{Entry: c.Entry, Call: c.Call})
		}
	}
	return s
}

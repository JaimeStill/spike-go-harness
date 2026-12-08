package session

import (
	"slices"

	"github.com/standards-lab/go-ai/protocol"
)

// Unanswered returns the function calls in items that no output answers, in the order items hold
// them. An output answers the latest call before it with its call id that no output answered yet,
// so a call whose id the model reuses after an answered call of the same id is unanswered.
//
// Items alone can't tell which of two calls that share an id in one turn an output answers; a branch's
// Stops can, so Session.Unanswered is the one to ask of a session.
func Unanswered(items []protocol.Item) []protocol.FunctionCall {
	var turn turnCalls
	for _, item := range items {
		turn.item(item)
	}
	calls := []protocol.FunctionCall{}
	for _, c := range turn.open() {
		calls = append(calls, c.call)
	}
	return calls
}

type turnCall struct {
	call      protocol.FunctionCall
	pending   *Pending
	suspended bool
	answered  bool
}

func (c turnCall) waits() bool { return c.pending != nil || c.suspended }

type turnCalls []turnCall

func openOn(branch []Entry) turnCalls {
	var turn turnCalls
	for _, e := range branch {
		switch data := e.Data.(type) {
		case Item:
			turn.item(data.Item)
		case Stop:
			turn.stop(data)
		}
	}
	return turn.open()
}

func (t turnCalls) open() turnCalls {
	return slices.DeleteFunc(t, func(c turnCall) bool { return c.answered })
}

func (t *turnCalls) item(item protocol.Item) {
	switch item := item.(type) {
	case protocol.FunctionCall:
		*t = append(t.open(), turnCall{call: item})
	case protocol.FunctionCallOutput:
		t.answer(item.CallID, nil)
	}
}

func (t turnCalls) answer(id string, except []int) bool {
	found := -1
	for i, c := range t {
		if c.answered || c.call.CallID != id || slices.Contains(except, i) {
			continue
		}
		found = i
		if c.waits() {
			break
		}
	}
	if found < 0 {
		return false
	}
	t[found].answered = true
	return true
}

func (t *turnCalls) stop(s Stop) {
	calls := *t
	var listed []int
	var as []turnCall
	list := func(stopped turnCall) {
		if i := calls.find(stopped.call, listed); i >= 0 {
			listed, as = append(listed, i), append(as, stopped)
		}
	}
	for _, p := range s.Pending {
		list(turnCall{call: p.Call, pending: &p})
	}
	for _, call := range s.Suspended {
		list(turnCall{call: call, suspended: true})
	}
	for n, i := range listed {
		if !calls[i].answered || calls.answer(calls[i].call.CallID, listed) {
			calls[i] = as[n]
		}
	}
	*t = calls.open()
}

func (t turnCalls) find(call protocol.FunctionCall, except []int) int {
	found := -1
	for i, c := range t {
		if c.call != call || slices.Contains(except, i) {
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
	for _, c := range t {
		switch {
		case c.pending != nil:
			s.Pending = append(s.Pending, c.pending.Clone())
		case c.suspended:
			s.Suspended = append(s.Suspended, c.call)
		}
	}
	return s
}

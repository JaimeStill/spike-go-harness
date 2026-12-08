package session

import (
	"slices"

	"github.com/standards-lab/go-ai/protocol"
)

// Unanswered returns the function calls in items that no output answers, in the order items hold
// them. An output answers the latest call before it with its call id that no output answered yet,
// so a call whose id the model reuses after an answered call of the same id is unanswered.
func Unanswered(items []protocol.Item) []protocol.FunctionCall {
	var open openCalls
	for _, item := range items {
		open.item(item)
	}
	calls := make([]protocol.FunctionCall, len(open))
	for i, c := range open {
		calls[i] = c.call
	}
	return calls
}

type openCall struct {
	call      protocol.FunctionCall
	pending   *Pending
	suspended bool
}

func (c openCall) stopped() bool { return c.pending != nil || c.suspended }

type openCalls []openCall

func openOn(branch []Entry) openCalls {
	var open openCalls
	for _, e := range branch {
		switch data := e.Data.(type) {
		case Item:
			open.item(data.Item)
		case Stop:
			open.stop(data)
		}
	}
	return open
}

func (o *openCalls) item(item protocol.Item) {
	switch item := item.(type) {
	case protocol.FunctionCall:
		*o = append(*o, openCall{call: item})
	case protocol.FunctionCallOutput:
		for i, c := range slices.Backward(*o) {
			if c.call.CallID == item.CallID {
				*o = slices.Delete(*o, i, i+1)
				return
			}
		}
	}
}

func (o openCalls) stop(s Stop) {
	taken := make([]bool, len(o))
	mark := func(stopped openCall) {
		for i, c := range o {
			if !taken[i] && c.call == stopped.call {
				taken[i], o[i] = true, stopped
				return
			}
		}
	}
	for _, p := range s.Pending {
		mark(openCall{call: p.Call, pending: &p})
	}
	for _, call := range s.Suspended {
		mark(openCall{call: call, suspended: true})
	}
}

func (o openCalls) waiting() Stop {
	var s Stop
	for _, c := range o {
		switch {
		case c.pending != nil:
			s.Pending = append(s.Pending, c.pending.Clone())
		case c.suspended:
			s.Suspended = append(s.Suspended, c.call)
		}
	}
	return s
}

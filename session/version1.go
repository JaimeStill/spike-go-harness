package session

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/store"
)

type stopPayload1 struct {
	entryPayload
	Pending   []pendingPayload1 `json:"pending,omitzero"`
	Suspended []jsontext.Value  `json:"suspended,omitzero"`
}

func (p stopPayload1) decode() (Stop, error) {
	pending, err := convert(p.Pending, "pending call", pendingPayload1.decode)
	if err != nil {
		return Stop{}, err
	}
	suspended, err := convert(p.Suspended, "suspended call", func(v jsontext.Value) (Suspended, error) {
		call, err := decodeCall(v)
		return Suspended{Call: call}, err
	})
	return Stop{Pending: pending, Suspended: suspended}, err
}

func encode1(e Entry) (store.Record, error) {
	if stop, ok := e.Data.(Stop); ok {
		return encodeStop1(e, stop)
	}
	record, err := encodeEntry(e)
	record.Version = 1
	return record, err
}

func encodeStop1(e Entry, s Stop) (store.Record, error) {
	pending, err := convert(s.Pending, "pending call", encodePending1)
	if err != nil {
		return store.Record{}, err
	}
	suspended, err := convert(s.Suspended, "suspended call", func(s Suspended) (jsontext.Value, error) { return encodeCall(s.Call) })
	if err != nil {
		return store.Record{}, err
	}
	record, err := encode(stopKind, stopPayload1{entryPayload{ID: e.ID, Parent: e.Parent, Time: e.Time}, pending, suspended})
	record.Version = 1
	return record, err
}

func (t turnCalls) after1(e Entry) turnCalls {
	switch data := e.Data.(type) {
	case Item:
		switch item := data.Item.(type) {
		case protocol.FunctionCall:
			return append(t.open(), turnCall{Entry: e.ID, Call: item, State: NeverStarted})
		case protocol.FunctionCallOutput:
			calls := slices.Clone(t)
			calls.answer1(item.CallID, nil)
			return calls
		}
	case Stop:
		return t.stop1(data)
	}
	return t
}

func (t turnCalls) answer1(id string, except []int) bool {
	found := -1
	for i, c := range t {
		if c.answered || c.Call.CallID != id || slices.Contains(except, i) {
			continue
		}
		found = i
		if c.State == Waiting {
			break
		}
	}
	if found < 0 {
		return false
	}
	t[found].answered = true
	return true
}

func (t turnCalls) stop1(s Stop) turnCalls {
	calls := slices.Clone(t)
	var listed []int
	var as []*Pending
	list := func(call protocol.FunctionCall, pending *Pending) {
		i := calls.find1(call, listed)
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
		if !calls[i].answered || calls.answer1(calls[i].Call.CallID, listed) {
			calls[i].answered = false
			calls[i].wait(as[n])
		}
	}
	return calls.open()
}

func (t turnCalls) find1(call protocol.FunctionCall, except []int) int {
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

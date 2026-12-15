package session

import (
	"errors"
	"fmt"
	"slices"

	"github.com/JaimeStill/spike-go-harness/store"
)

// ErrUnknownEntry is the error that moving to or forking at an entry the session doesn't hold matches.
var ErrUnknownEntry = errors.New("session: unknown entry")

// ErrUnanswered is the error that moving to or forking at an entry matches when a function call on the
// path to it has no output there and doesn't wait there, whether it never started or was cut off: the
// model can't be sent such a call, and nothing on the path says what it waits on.
var ErrUnanswered = errors.New("session: a call would be left unanswered")

type placed interface {
	on(path []node) error
}

type tree struct {
	at         store.Position
	entries    map[string]node
	leaf       string
	calls      turnCalls
	unfinished bool
}

func (t *tree) apply(r located) error {
	switch content := r.content.(type) {
	case node:
		if err := t.check(content.Entry); err != nil {
			return err
		}
		calls, err := t.callsAt(content.Parent)
		if err != nil {
			return err
		}
		if calls, err = calls.after(content); err != nil {
			return err
		}
		if d, ok := content.Data.(placed); ok {
			if err := d.on(t.path(content.Parent)); err != nil {
				return err
			}
		}
		t.add(calls, content)
	case move:
		if !t.holds(content.to) {
			return fmt.Errorf("it moves to %q, which no entry before it has as its id", content.to)
		}
		calls, err := t.callsAt(content.to)
		if err != nil {
			return err
		}
		t.move(calls, content.to)
	}
	t.at = r.at
	return nil
}

func (t *tree) check(e Entry) error {
	if t.holds(e.ID) {
		return fmt.Errorf("a second entry has the id %q", e.ID)
	}
	if !t.holds(e.Parent) {
		return fmt.Errorf("entry %q has the parent %q, which no entry before it has as its id", e.ID, e.Parent)
	}
	return nil
}

func (t *tree) holds(id string) bool {
	_, ok := t.entries[id]
	return ok || id == ""
}

func (t *tree) add(calls turnCalls, nodes ...node) {
	if t.entries == nil {
		t.entries = map[string]node{}
	}
	for _, n := range nodes {
		t.entries[n.ID] = n
		t.leaf, t.at = n.ID, n.Position
		switch n.Data.(type) {
		case Begin:
			t.unfinished = !n.Copied
		case End:
			t.unfinished = false
		}
	}
	t.calls = calls
}

func (t *tree) move(calls turnCalls, to string) {
	t.leaf, t.calls, t.unfinished = to, calls, false
}

func (t *tree) callsAt(entry string) (turnCalls, error) {
	if entry == t.leaf {
		return t.calls, nil
	}
	return callsOn(t.path(entry))
}

func (t *tree) path(entry string) []node {
	var path []node
	for entry != "" {
		n := t.entries[entry]
		path = append(path, n)
		entry = n.Parent
	}
	slices.Reverse(path)
	return path
}

func (t *tree) endingAt(entry string) (turnCalls, error) {
	if !t.holds(entry) {
		return nil, fmt.Errorf("%w %q", ErrUnknownEntry, entry)
	}
	calls, err := t.callsAt(entry)
	if err != nil {
		return nil, err
	}
	for _, c := range calls.open() {
		if c.State != Waiting {
			return nil, fmt.Errorf("%w: call %q of tool %q, %s, at entry %q", ErrUnanswered, c.Call.CallID, c.Call.Name, c.State, entry)
		}
	}
	return calls, nil
}

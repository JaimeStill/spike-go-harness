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
// path to it has no output there and is in no later Stop there: the model can't be sent such a call,
// and nothing on the path says what it waits on.
var ErrUnanswered = errors.New("session: a call would be left unanswered")

type tree struct {
	at      store.Position
	entries map[string]Entry
	leaf    string
}

func (t *tree) apply(r located) error {
	switch content := r.content.(type) {
	case Entry:
		if err := t.check(content); err != nil {
			return err
		}
		t.add(content)
	case move:
		if !t.holds(content.to) {
			return fmt.Errorf("it moves to %q, which no entry before it has as its id", content.to)
		}
		t.leaf = content.to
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

func (t *tree) add(e Entry) {
	if t.entries == nil {
		t.entries = map[string]Entry{}
	}
	t.entries[e.ID] = e
	t.leaf, t.at = e.ID, e.Position
}

func (t *tree) path(entry string) []Entry {
	var path []Entry
	for entry != "" {
		e := t.entries[entry]
		path = append(path, e)
		entry = e.Parent
	}
	slices.Reverse(path)
	return path
}

func (t *tree) canEndAt(entry string) error {
	if !t.holds(entry) {
		return fmt.Errorf("%w %q", ErrUnknownEntry, entry)
	}
	for _, c := range openOn(t.path(entry)) {
		if !c.waits() {
			return fmt.Errorf("%w: call %q of tool %q, at entry %q", ErrUnanswered, c.call.CallID, c.call.Name, entry)
		}
	}
	return nil
}

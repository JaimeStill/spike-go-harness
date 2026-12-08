package session

import (
	"context"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/store"
)

// Session is an open session, which Sessions.Create, Sessions.Open, Session.Fork, or Session.Child
// returns. Its entries form a tree, and its current branch is the path from a root to one of them: the
// last entry appended, unless a later Move names another.
//
// The methods are safe for concurrent use. Append, AppendAt, and Move take turns, and Fork and
// Child wait only on the store; the others never wait on it. What a method returns is the caller's
// own, and changing it changes nothing in the session.
//
// A Session holds what was stored when it was opened and what it has stored since. Once anything else
// appends to the stream, through another Session or another process, this one is stale: Branch, Items,
// Waiting, and Unanswered go on returning what it holds, and every later Append and Move stores nothing
// and fails, with an error matching store.ErrConflict unless it is refused first for what it was given.
// Sessions.Open returns a current one.
//
// An Append or Move that fails leaves the Session as it was. After an error that doesn't match
// store.ErrConflict it may still be stored, as store.Streams says of Append, and then the Session is
// stale too. Calling it again is safe: it either succeeds or conflicts, and never stores twice.
type Session struct {
	id       string
	sessions Sessions
	writing  chan struct{}
	mu       sync.RWMutex
	tree     tree
}

// ID returns the session's id, which Sessions.Open takes.
func (s *Session) ID() string { return s.id }

// Position returns the position the Session holds, which every Append and Move that stores something
// moves on. Read ahead of Items or Branch, it is never newer than what they return.
func (s *Session) Position() store.Position {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tree.at
}

// Append adds one entry for each of data to the end of the current branch, each the parent of the next,
// and returns them. They are stored whole or not at all. The current branch then ends at the last.
// With no data it stores nothing, and fails only where an append would.
//
// Append stores every field of data, or refuses the whole batch: for data or an item or content part
// of a type it doesn't know, pointers included, for text that isn't valid UTF-8, and for a function
// call output with both an Output and OutputParts. A function call's arguments are text, and keep
// their exact bytes. A function call may be stored before its output or its Stop.
func (s *Session) Append(ctx context.Context, data ...Data) ([]Entry, error) {
	return s.append(ctx, nil, data)
}

// AppendAt is Append for a caller that shares the Session: it adds the entries only when the Session
// is at the position at, which Position returned or the last entry it appended has. When another
// Append or Move has changed the Session since, AppendAt stores nothing and fails with an error
// matching store.ErrConflict, as it does when the Session is stale.
func (s *Session) AppendAt(ctx context.Context, at store.Position, data ...Data) ([]Entry, error) {
	return s.append(ctx, &at, data)
}

func (s *Session) append(ctx context.Context, at *store.Position, data []Data) ([]Entry, error) {
	var added []Entry
	err := s.write(ctx, func() ([]store.Record, error) {
		if at != nil && *at != s.tree.at {
			return nil, fmt.Errorf("%w: the session is at %d, not %d", store.ErrConflict, s.tree.at, *at)
		}
		records := make([]store.Record, len(data))
		added = make([]Entry, len(data))
		parent, now := s.tree.leaf, time.Now()
		for i, d := range data {
			e := Entry{ID: uuid.NewV7().String(), Parent: parent, Time: now.UTC(), Data: d}
			record, err := encodeEntry(e)
			if err != nil {
				return nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
			}
			content, err := decode(store.Stored{Record: record, Position: s.tree.at + store.Position(i) + 1})
			if err != nil {
				return nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
			}
			records[i], added[i], parent = record, content.(Entry), e.ID
		}
		return records, nil
	}, func() {
		for i, e := range added {
			s.tree.add(e)
			added[i] = e.clone()
		}
	})
	if err != nil {
		return nil, fmt.Errorf("session: appending to %q: %w", s.id, err)
	}
	return added, nil
}

// Move makes entry, on any branch, the end of the current branch, so the next Append follows it. An
// empty entry is the place before the first one: the branch is then empty, and the next Append starts a
// new root. The move is stored, and nothing else changes. Moving to where the branch already ends
// stores nothing.
//
// An entry the session doesn't hold is an error matching ErrUnknownEntry. An entry is refused with an
// error matching ErrUnanswered when the path from its root to it holds a function call that neither
// waits nor is answered on that path, as Stop says which do.
func (s *Session) Move(ctx context.Context, entry string) error {
	err := s.write(ctx, func() ([]store.Record, error) {
		if err := s.tree.canEndAt(entry); err != nil || entry == s.tree.leaf {
			return nil, err
		}
		record, err := encode(moveKind, movePayload{&entry})
		return []store.Record{record}, err
	}, func() { s.tree.leaf = entry })
	if err != nil {
		return fmt.Errorf("session: moving in %q: %w", s.id, err)
	}
	return nil
}

func (s *Session) write(ctx context.Context, prepare func() ([]store.Record, error), commit func()) error {
	select {
	case s.writing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.writing }()
	records, err := prepare()
	if err != nil {
		return err
	}
	at, err := s.sessions.Streams.Append(ctx, prefix+s.id, s.tree.at, records...)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	commit()
	s.tree.at = at
	return nil
}

// Branch returns the current branch's entries, from its root.
func (s *Session) Branch() []Entry {
	branch := s.branch()
	for i := range branch {
		branch[i] = branch[i].clone()
	}
	return branch
}

// Items returns the current branch's items, from its root: what the model is sent. A call in them with
// no output, waiting or not, needs one first; Session.Unanswered returns those calls.
func (s *Session) Items() []protocol.Item {
	var items []protocol.Item
	for _, e := range s.branch() {
		if item, ok := e.Data.(Item); ok {
			items = append(items, item.Clone().Item)
		}
	}
	return items
}

// Waiting returns the calls of the current branch that a Stop lists and no output answers yet, pending
// and suspended, each in the order the branch holds them. A call that several list is as the last has
// it.
func (s *Session) Waiting() Stop {
	return openOn(s.branch()).waiting()
}

// Unanswered returns the function calls of the current branch that no output answers, in the order the
// branch holds them: the waiting ones, which Waiting returns apart as pending and suspended, and the
// stranded ones, which no Stop lists, as when a process ended while a call's tool ran.
func (s *Session) Unanswered() (waiting, stranded []protocol.FunctionCall) {
	for _, c := range openOn(s.branch()) {
		if c.waits() {
			waiting = append(waiting, c.call)
		} else {
			stranded = append(stranded, c.call)
		}
	}
	return waiting, stranded
}

func (s *Session) branch() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tree.path(s.tree.leaf)
}

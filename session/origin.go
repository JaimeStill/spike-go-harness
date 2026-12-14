package session

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"path"
	"strings"
	"uuid"

	"github.com/JaimeStill/spike-go-harness/store"
)

// Origin is the session that another one came from. The set is closed: Fork and Child, each by value.
type Origin interface {
	origin()
}

// Fork is the origin of a session that Session.Fork started.
type Fork struct {
	// Session is the id of the session it was forked from, which may be in another store or deleted.
	Session string
	// Entry is the ID of the entry it was forked at; empty for the place before the first one.
	Entry string
	// Copied counts the entries copied, the session's first.
	Copied int
}

func (Fork) origin() {}

// Child is the origin of a session that Session.Child started.
type Child struct {
	// Session is the id of the session whose child it is.
	Session string
	// Call is the call id of the function call that started it.
	Call string
}

func (Child) origin() {}

// Origin returns where the session with id came from: a Fork, a Child, or nil for one that Create
// started. It reads only the session's header.
func (s Sessions) Origin(ctx context.Context, id string) (Origin, error) {
	s.require("Origin")
	origin, err := s.header(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("session: reading the origin of %q: %w", id, err)
	}
	return origin, nil
}

// List returns the ids of the children of the session with the id parent, but not of their children.
// An empty parent lists every session that is no child, forks included. A session the store doesn't
// hold has no children, unless one was started as it was deleted.
//
// The sequence is lazy and in no promised order, as store.Streams.List's is, and its body may delete
// the sessions it lists. An error ends it, with an empty id.
func (s Sessions) List(ctx context.Context, parent string) iter.Seq2[string, error] {
	s.require("List")
	return func(yield func(string, error) bool) {
		if parent != "" {
			if err := validateID(parent); err != nil {
				yield("", fmt.Errorf("session: listing the children of %q: %w", parent, err))
				return
			}
		}
		for id, err := range s.under(ctx, parent) {
			if err != nil {
				yield("", fmt.Errorf("session: listing the children of %q: %w", parent, err))
				return
			}
			if parentOf(id) == parent && !yield(id, nil) {
				return
			}
		}
	}
}

func (s Sessions) under(ctx context.Context, ancestor string) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		start := prefix
		if ancestor != "" {
			start += ancestor + "/"
		}
		for name, err := range s.Streams.List(ctx, start) {
			if err != nil {
				yield("", err)
				return
			}
			if id := strings.TrimPrefix(name, prefix); validateID(id) == nil && !yield(id, nil) {
				return
			}
		}
	}
}

// Fork starts a session in to, which may be another store, with a copy of the path from a root to
// entry, on any branch, and returns it open. The copied entries keep their IDs, parents, and times,
// and have Copied set, as those copied before into a fork of a fork do. The path's moves and the other
// branches aren't copied. An empty entry is the place before the first one, so the fork has no
// entries. The fork isn't unfinished, even when it copies a Begin with no End.
//
// The fork is never a child, even of a child, and has its own scratch. It stands alone: nothing done
// to this session afterwards, its deletion included, changes the fork.
//
// The bytes of the path's images and audio clips are copied into the blobs of to, those that an older
// entry holds itself included, so the fork's copy of that entry has Blobs. Bytes that are missing here are
// missing in the fork too, and an older image whose data URL can't be read is copied as it is. The path's
// artifacts are copied likewise, and keep their versions.
//
// Fork refuses the entries that Move does, with the same errors. It copies what this Session holds,
// stale or not, and writes nothing to its stream. The fork is stored whole or not at all; after an
// error it may be stored, and its blobs are kept or deleted as Append's are. Fork panics when to.Streams
// is nil.
func (s *Session) Fork(ctx context.Context, to Sessions, entry string) (*Session, error) {
	if to.Streams == nil {
		panic("session: Session.Fork requires to.Streams")
	}
	copied, calls, err := s.pathTo(entry)
	if err != nil {
		return nil, fmt.Errorf("session: forking %q: %w", s.id, err)
	}
	id := uuid.NewV7().String()
	forked, err := to.start(ctx, id, Fork{Session: s.id, Entry: entry, Copied: len(copied)}, calls, copied, s.copying(id, copied))
	if err != nil {
		return nil, fmt.Errorf("session: forking %q: %w", s.id, err)
	}
	return forked, nil
}

func (s *Session) pathTo(entry string) ([]node, turnCalls, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	calls, err := s.tree.endingAt(entry)
	if err != nil {
		return nil, nil, err
	}
	return s.tree.path(entry), calls, nil
}

// Child starts a session with no entries, as a child of this one, for the function call with callID,
// and returns it open. Its id is this session's, a slash, and a UUIDv7 of its own, and deleting this
// session deletes it.
//
// Child doesn't look the call up, so this session needn't hold it, though an answer stores a call before
// its tool runs. One call may start several children. Child writes nothing to this session's stream, so
// it never makes a Session stale, and a stale one may start children.
//
// A session the store no longer holds is an error matching store.ErrNotFound. Children may have
// children, as deep as their streams' names fit in store.MaxName, which is twelve below a session that
// is no child; a deeper one is an error matching store.ErrInvalidName. After another error an empty
// child may be stored.
func (s *Session) Child(ctx context.Context, callID string) (*Session, error) {
	child, err := s.child(ctx, callID)
	if err != nil {
		return nil, fmt.Errorf("session: starting a child of %q: %w", s.id, err)
	}
	return child, nil
}

func (s *Session) child(ctx context.Context, callID string) (*Session, error) {
	id := s.id + "/" + uuid.NewV7().String()
	if err := store.ValidateName(prefix + id); err != nil {
		return nil, fmt.Errorf("it would be nested too deep: %w", err)
	}
	if _, err := s.sessions.header(ctx, s.id); err != nil {
		return nil, err
	}
	return s.sessions.start(ctx, id, Child{Session: s.id, Call: callID}, nil, nil, nil)
}

func (s Sessions) start(ctx context.Context, id string, origin Origin, calls turnCalls, copied []node, uploads []upload) (*Session, error) {
	head, err := encode(headerKind, encodeOrigin(origin))
	if err != nil {
		return nil, err
	}
	started := s.session(id)
	records := []store.Record{head}
	for i, n := range copied {
		record, err := encodeNode(n)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
		copied[i].Position, copied[i].Copied = store.Position(len(records)), true
	}
	started.tree.add(calls, copied...)
	if started.tree.at, err = s.store(ctx, id, 0, records, uploads); err != nil {
		return nil, err
	}
	return started, nil
}

func encodeOrigin(origin Origin) headerPayload {
	switch origin := origin.(type) {
	case Fork:
		return headerPayload{Fork: &forkPayload{origin.Session, origin.Entry, origin.Copied}}
	case Child:
		return headerPayload{Child: &childPayload{&origin.Call}}
	default:
		return headerPayload{}
	}
}

func (p headerPayload) decode() (header, error) {
	switch {
	case p.Fork != nil && p.Child != nil:
		return header{}, errors.New("a session is both a fork and a child")
	case p.Fork != nil:
		if err := validateID(p.Fork.Session); err != nil {
			return header{}, fmt.Errorf("a fork's session %q: %w", p.Fork.Session, err)
		}
		if p.Fork.Copied < 0 || (p.Fork.Copied == 0) != (p.Fork.Entry == "") {
			return header{}, fmt.Errorf("a fork at entry %q has %d copied entries", p.Fork.Entry, p.Fork.Copied)
		}
		return header{Fork(*p.Fork)}, nil
	case p.Child != nil:
		if p.Child.Call == nil {
			return header{}, errors.New("a child names no call")
		}
		return header{Child{Call: *p.Child.Call}}, nil
	default:
		return header{}, nil
	}
}

func (h header) of(id string) (Origin, error) {
	child, ok := h.origin.(Child)
	if child.Session = parentOf(id); ok != (child.Session != "") {
		return nil, errors.New("a session's header and its id disagree on whether it is a child")
	}
	if ok {
		return child, nil
	}
	return h.origin, nil
}

func copiedInto(origin Origin) store.Position {
	fork, _ := origin.(Fork)
	return store.Position(fork.Copied)
}

func parentOf(id string) string {
	if !strings.Contains(id, "/") {
		return ""
	}
	return path.Dir(id)
}

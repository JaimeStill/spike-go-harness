package session

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"uuid"

	"github.com/JaimeStill/spike-go-harness/store"
)

const prefix = "sessions/"

// Sessions is the sessions a store holds. Each is the stream sessions/<id>, where the id is a UUIDv7,
// so a session's id also says when it was created.
//
// A session's records have five kinds, all at version 1, and each payload is a JSON object:
//
//   - session/header opens the stream, and has no members.
//   - session/item, session/response, and session/stop are entries: each has its id, its parent unless
//     it starts a root, and its time. An item's item is in Open Responses' shape, and the audio part
//     that spec lacks is go-ai's extension, go-ai:input_audio. A response has its call, model, usage,
//     and took_ns, in nanoseconds. A stop has its pending calls, each with its call, its arguments as a
//     JSON string, its value, and its always rule, and its suspended calls.
//   - session/move makes its entry the end of the current branch; an empty one is the place before
//     the first entry.
//
// A session is unreadable when it holds a record of another kind or a newer version, one with a member
// or an item type not known here, no header or a second one, two entries with one id, or an entry or
// a move that names no entry before it. Open then fails. Read finds the faults that a record it reads
// shows alone, and yields the entries before one and then an error, so nothing is skipped; a repeated
// id, or an entry or a move that names no entry before it, only Open finds.
//
// Opening or reading a session the store doesn't hold is an error matching store.ErrNotFound, and an
// id that isn't a UUID in its lowercase hyphenated form is one matching store.ErrInvalidName.
//
// Every method panics when Streams is nil.
type Sessions struct {
	// Streams holds the sessions' streams. It is required.
	Streams store.Streams
}

// Create starts a session with no entries, and returns it open. After an error an empty session may
// be stored.
func (s Sessions) Create(ctx context.Context) (*Session, error) {
	s.require("Create")
	opened := s.session(uuid.NewV7().String())
	record, err := encode(headerKind, headerPayload{})
	if err != nil {
		return nil, fmt.Errorf("session: creating a session: %w", err)
	}
	if opened.tree.at, err = s.Streams.Append(ctx, prefix+opened.id, 0, record); err != nil {
		return nil, fmt.Errorf("session: creating a session: %w", err)
	}
	return opened, nil
}

// Open opens the session with id as it is stored now: its entries, and its current branch. It reads
// the whole stream.
func (s Sessions) Open(ctx context.Context, id string) (*Session, error) {
	s.require("Open")
	opened := s.session(id)
	opened.tree.at = 1
	for r, err := range s.read(ctx, id, 0) {
		if err == nil {
			err = at(r.at, opened.tree.apply(r))
		}
		if err != nil {
			return nil, fmt.Errorf("session: opening %q: %w", id, err)
		}
	}
	return opened, nil
}

// Read returns the entries of the session with id whose position is greater than after, on every
// branch, in the order they were appended. A read after 0 starts at the first entry, and one after
// the Position of any entry goes on from there, whether or not it was the last of its append.
//
// The sequence is lazy, as store.Streams.Read's is, and an error ends it, with a zero Entry. Each
// range reads the session's header and then the records after the position, and no others.
func (s Sessions) Read(ctx context.Context, id string, after store.Position) iter.Seq2[Entry, error] {
	s.require("Read")
	return func(yield func(Entry, error) bool) {
		for r, err := range s.read(ctx, id, after) {
			if err != nil {
				yield(Entry{}, fmt.Errorf("session: reading %q: %w", id, err))
				return
			}
			if e, ok := r.content.(Entry); ok && !yield(e, nil) {
				return
			}
		}
	}
}

func (s Sessions) read(ctx context.Context, id string, after store.Position) iter.Seq2[located, error] {
	return func(yield func(located, error) bool) {
		if err := s.header(ctx, id); err != nil {
			yield(located{}, err)
			return
		}
		for stored, err := range s.Streams.Read(ctx, prefix+id, max(after, 1)) {
			if err != nil {
				yield(located{}, err)
				return
			}
			content, err := decode(stored)
			if _, ok := content.(header); ok {
				err = errors.New("a second header")
			}
			if err != nil {
				yield(located{}, at(stored.Position, err))
				return
			}
			if !yield(located{stored.Position, content}, nil) {
				return
			}
		}
	}
}

func (s Sessions) header(ctx context.Context, id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	for stored, err := range s.Streams.Read(ctx, prefix+id, 0) {
		if err != nil {
			return err
		}
		content, err := decode(stored)
		if err != nil {
			return at(stored.Position, err)
		}
		if _, ok := content.(header); !ok {
			return at(stored.Position, fmt.Errorf("the session starts with kind %q, not a header", stored.Kind))
		}
		return nil
	}
	return store.ErrNotFound
}

func at(position store.Position, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the record at position %d: %w", position, err)
}

func (s Sessions) session(id string) *Session {
	return &Session{id: id, streams: s.Streams, writing: make(chan struct{}, 1)}
}

func (s Sessions) require(method string) {
	if s.Streams == nil {
		panic(fmt.Sprintf("session: Sessions.%s requires Streams", method))
	}
}

func validateID(id string) error {
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		return fmt.Errorf("%w: a session's id is a lowercase UUID", store.ErrInvalidName)
	}
	return nil
}

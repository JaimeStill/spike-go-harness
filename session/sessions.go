package session

import (
	"context"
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
// a move that names no entry before it. Open then fails, and Read yields the entries before the fault
// and then an error, so nothing is skipped.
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
	for _, err := range s.read(ctx, id, &opened.tree) {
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
// range reads the stream from its start, whatever after is, since an entry is checked against those
// before it.
func (s Sessions) Read(ctx context.Context, id string, after store.Position) iter.Seq2[Entry, error] {
	s.require("Read")
	return func(yield func(Entry, error) bool) {
		for e, err := range s.read(ctx, id, &tree{}) {
			if err != nil {
				yield(Entry{}, fmt.Errorf("session: reading %q: %w", id, err))
				return
			}
			if e.Position > after && !yield(e, nil) {
				return
			}
		}
	}
}

func (s Sessions) read(ctx context.Context, id string, into *tree) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		if err := validateID(id); err != nil {
			yield(Entry{}, err)
			return
		}
		for stored, err := range s.Streams.Read(ctx, prefix+id, 0) {
			if err != nil {
				yield(Entry{}, err)
				return
			}
			e, ok, err := into.apply(stored)
			if err != nil {
				yield(Entry{}, fmt.Errorf("the record at position %d: %w", stored.Position, err))
				return
			}
			if ok && !yield(e, nil) {
				return
			}
		}
		if into.at == 0 {
			yield(Entry{}, store.ErrNotFound)
		}
	}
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

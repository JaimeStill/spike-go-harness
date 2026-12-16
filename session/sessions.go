package session

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"uuid"

	"github.com/JaimeStill/spike-go-harness/store"
)

const prefix = "sessions/"

// Sessions is the sessions a store holds. Each is the stream sessions/<id>, where the id is a UUIDv7,
// so a session's id also says when it was created. A child's id is its parent's, a slash, and a UUIDv7
// of its own, so its stream is sessions/<parent>/<child>. Every method that takes an id takes a
// child's.
//
// A session's records have twelve kinds, and each payload is a JSON object. session/item is at version 6,
// session/stop and session/pin at version 2, and the others at version 1:
//
//   - session/header opens the stream. A fork's has a fork, with the session it was forked from, the
//     entry unless it was forked before the first one, and how many entries were copied, which are the
//     records that follow. A child's has a child, with the call that started it. Any other session's
//     has no members.
//   - session/item, session/response, session/usage, session/stop, session/begin, session/end,
//     session/tool_start, session/clearing, session/checkpoint, and session/pin are entries: each has its
//     id, its parent unless it starts a root, and its time. An item's item is in Open Responses' shape,
//     and the audio part that spec lacks is go-ai's extension, go-ai:input_audio; an output that names its
//     call has the call's entry as its answers. An image whose bytes are kept apart has an empty
//     image_url, and such a clip no data; the item's blobs then give each one's part, counted from 0, its
//     media type, and its size in bytes. An item that a fork copied from version 1 with such a part has
//     older, which is true. An output that came with artifacts has them as its artifacts, in order, each
//     with its name, its media type as type, and its size in bytes. An output that is never cleared has
//     keep_output, which is true, and an item that was an answer's new input has input, which is true. An
//     output whose artifacts have a role given for who saved them has it as its saved_by, user or assistant. A
//     response has its call, model, usage, and took_ns, in nanoseconds. A usage, of a request that isn't a
//     model call of the answer, has its model and usage. A stop has its pending calls, each with its entry, its
//     call, its arguments as a JSON string, its value, and its always rule, and its suspended calls, each with
//     its entry and its call. A begin has nothing more. An end has its outcome: finished, stopped, failed, or
//     cancelled. A tool start has the entry of the call it starts, its arguments as a JSON string, and its
//     run_key. A clearing has the entries of the outputs it clears as its outputs. A checkpoint has its
//     summary, the entry it keeps from as its first, the scratch files it lists and how many more there were as
//     its files and more, and the tokens estimated before and after it. A pin has the entry it pins, and its
//     key and its version when it has them.
//   - session/move makes its entry the end of the current branch; an empty one is the place before
//     the first entry.
//
// Before version 6, an item has no saved_by, so its artifacts are read as the assistant's. Before version 5,
// it also has no input, so nothing says that it was an answer's new input. Before version 4, it also has no
// keep_output, so nothing says that its output is never cleared. Before version 3, it also has no blobs and no
// artifacts, and its images and clips hold their bytes. At version 1, it has no answers either, a stop has no
// entries, its suspended calls being the calls alone, and a pin has no key and no version. All are still read,
// those of version 1 as an Item with no Answers, as a Stop whose calls have no Entry, and as a Pin with no
// Key, and mean what they did, as Stop and Pin say. Those of version 1 are copied into a fork at version 1,
// but for an item whose images or clips the fork keeps apart.
//
// The bytes of an image or a clip are the blob sessions/<session>/<entry>/part-<part>, and those of an
// artifact sessions/<session>/<entry>/artifact-<index>, its index counted from 0. The session and the
// entry are their ids, or, for an id that isn't one UUID, such as a child's, the SHA-256 of the id in
// lowercase base32 with no padding. No two sessions share a blob.
//
// A session is unreadable when it holds a record of another kind or a newer version, one with a member or
// an item type not known here, one that Session.Append would refuse, such stops aside and images whose
// data URL can't be read, one whose blobs don't fit its parts, no header or a second one, a header that
// doesn't fit its id, fewer entries than a fork's header counts, two entries with one id, or an entry or
// a move that names no entry before it. Open then fails. Read finds the faults that a record it reads
// shows alone, and yields the entries before one and then an error, so nothing is skipped; the last
// three, and a tool start, a stop, an output, a clearing, a checkpoint, or a pin that names an entry its path
// doesn't allow, only Open finds.
//
// Opening or reading a session the store doesn't hold is an error matching store.ErrNotFound. An id
// that isn't UUIDs in their lowercase hyphenated form joined by slashes, or is too long for a stream's
// name, is one matching store.ErrInvalidName.
//
// Every method panics when Streams is nil, but for Part and OpenArtifact, which read no stream.
type Sessions struct {
	// Streams holds the sessions' streams. It is required.
	Streams store.Streams
	// Blobs holds the bytes of the sessions' images, audio clips, and artifacts. Several Sessions may
	// share one, as when a session is forked into other Streams. With nil, they are files: the blobs of a
	// store/jsonl Store in the directory .artifacts, beside the sessions' scratch directories, where
	// Program and ScratchDir say. It is made when bytes are first stored, under the rules a scratch is,
	// opened for each use, and closed after it. Bytes are looked for only where Blobs says now, so those
	// stored under another setting are missing.
	//
	// With Blobs, Program, and ScratchDir all unset, a session stores any item but one with bytes to keep
	// apart, and Session.Append refuses that. It refuses it too, with an error matching
	// errors.ErrUnsupported, where Blobs is nil and the system has no flock, or no default location, as on
	// Windows.
	Blobs store.Blobs
	// Program is the name of the host's program, such as "lab". It selects the default location of the
	// sessions' scratch: agent/<program> in the user's home directory, with one directory for each
	// session, side by side. It is a single directory name in UTF-8, of at most 255 bytes, with no slash,
	// backslash, or control character. Opening a scratch and Delete fail when it is another. It isn't used
	// when ScratchDir is set. With neither set, a session has no scratch: opening one fails, and Delete has
	// none to remove.
	//
	// What is missing below the home directory is made, with mode 0700, when a scratch is first opened,
	// and nothing that exists has its mode changed. Opening a scratch and Delete refuse the location
	// unless it meets these rules, so no other user but root can reach a scratch or put another directory
	// in its place:
	//
	//   - The home directory and agent each belong to the current user or root. Others may read them, but
	//     only a directory with the sticky bit may be writable by its group or by others.
	//   - The program's directory belongs to the current user, and its mode gives its group and others
	//     nothing, which closes all that is below it, whatever its mode.
	//   - A session's directory belongs to the current user when it is opened.
	//   - None of the three below the home directory is a symbolic link.
	//
	// They also fail when HOME isn't set to the absolute path of a directory that exists, since a scratch
	// can then be neither made nor found. Where the system has no such owner to check, as on Windows,
	// there is no default, and Session.Scratch fails with an error matching errors.ErrUnsupported.
	Program string
	// ScratchDir is the directory that holds the sessions' scratch, one directory each, side by side, in
	// place of the default that Program selects. It is made, with mode 0700, when it is missing, and who
	// else can reach it is the host's to decide.
	ScratchDir string
}

// Create starts a session with no entries, and returns it open. After an error an empty session may
// be stored.
func (s Sessions) Create(ctx context.Context) (*Session, error) {
	s.require("Create")
	created, err := s.start(ctx, uuid.NewV7().String(), nil, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("session: creating a session: %w", err)
	}
	return created, nil
}

// Open opens the session with id as it is stored now: its entries, and its current branch. It reads
// the whole stream.
func (s Sessions) Open(ctx context.Context, id string) (*Session, error) {
	s.require("Open")
	opened, err := s.open(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("session: opening %q: %w", id, err)
	}
	return opened, nil
}

func (s Sessions) open(ctx context.Context, id string) (*Session, error) {
	origin, err := s.header(ctx, id)
	if err != nil {
		return nil, err
	}
	opened := s.session(id)
	opened.tree.at = 1
	for r, err := range s.after(ctx, id, origin, 1) {
		if err != nil {
			return nil, err
		}
		if err := opened.tree.apply(r); err != nil {
			return nil, at(r.at, err)
		}
	}
	if held := store.Position(len(opened.tree.entries)); held < copiedInto(origin) {
		return nil, fmt.Errorf("it holds %d entries, and its header says %d were copied", held, copiedInto(origin))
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
		origin, err := s.header(ctx, id)
		if err != nil {
			yield(Entry{}, fmt.Errorf("session: reading %q: %w", id, err))
			return
		}
		for r, err := range s.after(ctx, id, origin, max(after, 1)) {
			if err != nil {
				yield(Entry{}, fmt.Errorf("session: reading %q: %w", id, err))
				return
			}
			if n, ok := r.content.(node); ok && !yield(n.Entry, nil) {
				return
			}
		}
	}
}

func (s Sessions) after(ctx context.Context, id string, origin Origin, after store.Position) iter.Seq2[located, error] {
	return func(yield func(located, error) bool) {
		for stored, err := range s.Streams.Read(ctx, prefix+id, after) {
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
			if n, ok := content.(node); ok {
				n.Copied = n.Position <= 1+copiedInto(origin)
				content = n
			}
			if !yield(located{stored.Position, content}, nil) {
				return
			}
		}
	}
}

func (s Sessions) header(ctx context.Context, id string) (Origin, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}
	for stored, err := range s.Streams.Read(ctx, prefix+id, 0) {
		if err != nil {
			return nil, err
		}
		content, err := decode(stored)
		if err != nil {
			return nil, at(stored.Position, err)
		}
		head, ok := content.(header)
		if !ok {
			return nil, at(stored.Position, fmt.Errorf("the session starts with kind %q, not a header", stored.Kind))
		}
		origin, err := head.of(id)
		return origin, at(stored.Position, err)
	}
	return nil, store.ErrNotFound
}

func at(position store.Position, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the record at position %d: %w", position, err)
}

func (s Sessions) session(id string) *Session {
	return &Session{id: id, sessions: s, writing: make(chan struct{}, 1)}
}

func (s Sessions) require(method string) {
	if s.Streams == nil {
		panic(fmt.Sprintf("session: Sessions.%s requires Streams", method))
	}
}

func validateID(id string) error {
	for segment := range strings.SplitSeq(id, "/") {
		if parsed, err := uuid.Parse(segment); err != nil || parsed.String() != segment {
			return fmt.Errorf("%w: a session's id is lowercase UUIDs joined by slashes", store.ErrInvalidName)
		}
	}
	return store.ValidateName(prefix + id)
}

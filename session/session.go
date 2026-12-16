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
// appends to the stream, through another Session or another process, this one is stale: Branch, Last,
// Items, Waiting, Unanswered, and Unfinished go on returning what it holds, and every later Append and
// Move stores nothing and fails, with an error matching store.ErrConflict unless it is refused first for
// what it was given. Sessions.Open returns a current one.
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
// call output with both an Output and OutputParts. It also refuses an End with an unknown outcome, and
// a ToolStart, a Stop, a Clearing, a Checkpoint, a Pin, or an Item's Answers that its type's documentation
// doesn't allow. A function call's arguments are text, and keep their exact bytes. A function call may be stored
// before its ToolStart, its output, or its Stop.
//
// The bytes of each image and audio clip in a message or a function call output are stored in
// Sessions.Blobs, and the entries returned refer to them, as Item.Blobs says. Append refuses an image whose
// data URL isn't base64 with a media type, and an Item that has Blobs: to store an entry's item again, give
// its parts whole, as Part returns them. The Data of each of an Item's Artifacts is stored there too, and the
// entries returned have its Size instead, as Artifact says. Append refuses artifacts on any item but a
// function call output, one whose Name or Type Artifact's documentation doesn't allow, and one with a Size. It
// refuses an Item's SavedBy that its documentation doesn't allow.
//
// Bytes are stored once the whole batch is checked and the stream is found where the Session has it. When
// the entries aren't stored after all, for the bytes of one of them, the end of ctx, or an error matching
// store.ErrConflict, Append deletes the bytes it stored, though ctx has ended. After any other error the
// entries may be stored, so their bytes stay. A crash during an Append may leave bytes that no entry
// refers to, which nothing deletes.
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
	var nodes []node
	var calls turnCalls
	err := s.write(ctx, func() ([]store.Record, []upload, error) {
		if at != nil && *at != s.tree.at {
			return nil, nil, fmt.Errorf("%w: the session is at %d, not %d", store.ErrConflict, s.tree.at, *at)
		}
		records := make([]store.Record, len(data))
		var uploads []upload
		nodes = make([]node, len(data))
		parent, now := s.tree.leaf, time.Now().UTC()
		calls = s.tree.calls
		for i, d := range data {
			if pin, ok := d.(Pin); ok {
				resolved, err := pin.resolve(nodes[:i])
				if err != nil {
					return nil, nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
				}
				d = resolved
			}
			e := Entry{ID: uuid.NewV7().String(), Parent: parent, Time: now, Data: d}
			taken, err := e.takeBytes(s.id)
			if err != nil {
				return nil, nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
			}
			uploads = append(uploads, taken...)
			record, err := encodeEntry(e)
			if err != nil {
				return nil, nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
			}
			content, err := decode(store.Stored{Record: record, Position: s.tree.at + store.Position(i) + 1})
			if err != nil {
				return nil, nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
			}
			records[i], nodes[i], parent = record, content.(node), e.ID
			if calls, err = calls.after(nodes[i]); err != nil {
				return nil, nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
			}
			if d, ok := nodes[i].Data.(placed); ok {
				if err := d.on(append(s.tree.path(s.tree.leaf), nodes[:i]...)); err != nil {
					return nil, nil, fmt.Errorf("entry %d of %d: %w", i+1, len(data), err)
				}
			}
		}
		return records, uploads, nil
	}, func() {
		s.tree.add(calls, nodes...)
		added = entriesOf(nodes)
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
// waits nor is answered on that path, as OpenCall's State says: one that never started or was cut off.
func (s *Session) Move(ctx context.Context, entry string) error {
	var calls turnCalls
	stays := false
	err := s.write(ctx, func() ([]store.Record, []upload, error) {
		var err error
		if calls, err = s.tree.endingAt(entry); err != nil {
			return nil, nil, err
		}
		if stays = entry == s.tree.leaf; stays {
			return nil, nil, nil
		}
		record, err := encode(moveKind, movePayload{&entry})
		return []store.Record{record}, nil, err
	}, func() {
		if !stays {
			s.tree.move(calls, entry)
		}
	})
	if err != nil {
		return fmt.Errorf("session: moving in %q: %w", s.id, err)
	}
	return nil
}

func (s *Session) write(ctx context.Context, prepare func() ([]store.Record, []upload, error), commit func()) error {
	select {
	case s.writing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.writing }()
	records, uploads, err := prepare()
	if err != nil {
		return err
	}
	at, err := s.sessions.store(ctx, s.id, s.tree.at, records, uploads)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	commit()
	s.tree.at = at
	return nil
}

// Branch returns the current branch's entries, from its root. Their images and audio clips are without the
// bytes that Item.Blobs refers to, and their Artifacts without Data, as they are in every entry this package
// returns.
func (s *Session) Branch() []Entry {
	return entriesOf(s.branch())
}

// Last returns the current branch's last entry, which Branch ends with, without copying the rest. When
// the branch is empty, as in a new session or after a Move before the first entry, it returns a zero
// Entry and false.
func (s *Session) Last() (last Entry, ok bool) {
	s.mu.RLock()
	n, ok := s.tree.entries[s.tree.leaf]
	s.mu.RUnlock()
	return n.Clone(), ok
}

// Items returns the current branch's items, from its root, each as it was stored. They are what the model is
// sent, but for what a Clearing or a Checkpoint leaves out, as Compacted says. A call in them with no output,
// waiting or not, needs one first; Session.Unanswered returns those calls. Images and audio clips are without
// their bytes, as in Branch's entries, and Part returns them whole.
func (s *Session) Items() []protocol.Item {
	var items []protocol.Item
	for _, e := range s.branch() {
		if item, ok := e.Data.(Item); ok {
			items = append(items, item.Clone().Item)
		}
	}
	return items
}

// Waiting returns the calls of the current branch that a Stop lists, and that neither an output answers
// nor a ToolStart starts since, pending and suspended, each in the order the branch holds them. A call
// that several list is as the last has it. Each call has its entry, whether or not the stored Stop names
// it, so Append takes what Waiting returns.
func (s *Session) Waiting() Stop {
	return s.calls().waiting()
}

// Unanswered returns the function calls of the current branch that no output answers, in the order the
// branch holds them, each with how far it got and what is stored to run it. Those whose State is
// Waiting are the ones Waiting returns apart as pending and suspended.
//
// An output whose Item names a call in Answers answers that call, whatever else is open. One that names
// none answers the call with its call id that was started last and is cut off. When no such call is cut
// off, it answers the first one waiting, and then the first one never started. An output stored before
// outputs named calls follows an older rule, which Stop describes.
func (s *Session) Unanswered() []OpenCall {
	var open []OpenCall
	for _, c := range s.calls().open() {
		open = append(open, c.clone())
	}
	return open
}

// Unfinished reports whether the session's last answer began and hasn't ended: the last Begin, End, or
// move in its stream is a Begin that Fork didn't copy. It is a property of the stream in the order it
// was appended, not of the current branch. A Move that stores nothing changes nothing, and a session
// that holds no Begin is never unfinished.
//
// It can't tell an answer that is still running, here or in another process, from one whose process
// died: the stream reads the same. Knowing which answers run is the host's.
func (s *Session) Unfinished() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tree.unfinished
}

func (s *Session) calls() turnCalls {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tree.calls
}

func (s *Session) branch() []node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tree.path(s.tree.leaf)
}

func entriesOf(nodes []node) []Entry {
	var entries []Entry
	for _, n := range nodes {
		entries = append(entries, n.Clone())
	}
	return entries
}

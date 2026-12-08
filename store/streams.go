package store

import (
	"context"
	"errors"
	"iter"
)

// ErrConflict is the error that an append at a position the stream isn't at matches.
var ErrConflict = errors.New("store: the stream is at another position")

// Position is a place in a stream: the count of the records before it. An empty stream is at 0, and
// a stream of three records is at 3.
type Position int64

// Streams holds append-only streams of records, each named by a slash-separated path that passes
// ValidateName.
//
// A stream exists while it holds a record. A missing stream is an empty one, at position 0, whether
// it was never appended to or was deleted. A name is safest not reused after a delete: the new
// stream's positions start over, so a writer still holding a position of the old one conflicts only
// until the new one reaches it.
//
// The methods are safe for concurrent use. A loop over Read or List may call any of them from its
// body, on the same stream too, and may be left early. A store owns its bytes: changing a payload
// after appending it, or one that was read, changes nothing stored.
//
// A name that ValidateName refuses fails with an error matching ErrInvalidName. A method called with
// a context that is done fails with an error matching the context's, and changes nothing.
type Streams interface {
	// Append adds records to the end of stream, in order, and returns the stream's new position.
	//
	// The stream must be at the position at; otherwise Append fails with an error matching
	// ErrConflict. Of several appends at one position, exactly one succeeds. An append of no records
	// makes the same check, stores nothing, and returns at; it doesn't create the stream.
	//
	// The records are stored whole or not at all, and no read yields only part of an append. An
	// error matching ErrConflict, ErrInvalidName, or ErrInvalidRecord means none was stored. After
	// any other error, such as a context that ends during the append, either may be true, and
	// reading the stream tells which.
	Append(ctx context.Context, stream string, at Position, records ...Record) (Position, error)

	// Read returns the stream's records whose position is greater than after, in order, so a read
	// after 0 starts at the first record and one after the stream's position is empty.
	//
	// The sequence is lazy: nothing is read until it is ranged over, and each range reads again. It
	// yields every record stored when the range starts; one appended during the range may be yielded
	// or not, and deleting the stream may end it early. An error ends the sequence, with a zero
	// Stored. When ctx ends during the range, the next step yields its error.
	Read(ctx context.Context, stream string, after Position) iter.Seq2[Stored, error]

	// List returns the names of the streams that start with prefix, in no promised order. The match
	// is on the name's bytes, not its segments: sessions/1 matches itself, sessions/1/child, and
	// sessions/10, and sessions/1/ matches only the second. The prefix needn't be a valid name; an
	// empty one matches every stream, and one that no valid name starts with matches none.
	//
	// The sequence is lazy, as Read's is. It yields each stream that exists throughout the range
	// once; one created or deleted during it may be yielded or not. An error ends the sequence, with
	// an empty name. When ctx ends during the range, the next step yields its error.
	List(ctx context.Context, prefix string) iter.Seq2[string, error]

	// Delete deletes the stream and all its records, and no other stream: those under its path stay.
	// Deleting a missing stream succeeds.
	Delete(ctx context.Context, stream string) error
}

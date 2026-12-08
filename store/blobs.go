package store

import (
	"context"
	"errors"
	"io"
)

// ErrNotFound is the error that opening a missing blob matches.
var ErrNotFound = errors.New("store: not found")

// Blobs holds immutable byte sequences, each under a key its caller chooses: a slash-separated path
// that passes ValidateName. Keys and stream names are separate, so a blob and a stream may share one.
//
// A caller puts a key once and never again, even after deleting it. A backend needn't detect a
// second put: it may fail or may replace the blob.
//
// The methods are safe for concurrent use. A key that ValidateName refuses fails with an error
// matching ErrInvalidName. A method called with a context that is done fails with an error matching
// the context's, and changes nothing.
type Blobs interface {
	// Put stores the bytes of body, read to its end, under key. The blob can be opened once Put
	// returns, and is never stored in part: when body fails, Put fails and stores nothing. After any
	// other error the whole blob may be stored or none of it. Put doesn't close body.
	Put(ctx context.Context, key string, body io.Reader) error

	// Open returns the blob's bytes, which the caller closes, at any point. A missing blob fails
	// with an error matching ErrNotFound. The context covers the reads too, so one that ends before
	// the last read may fail it, as may deleting the blob.
	Open(ctx context.Context, key string) (io.ReadCloser, error)

	// Delete deletes the blob, and no other: those under its path stay. Deleting a missing blob
	// succeeds.
	Delete(ctx context.Context, key string) error
}

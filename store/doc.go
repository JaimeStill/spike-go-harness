// Package store is the storage every layer plugs into: append-only named streams of versioned
// records, and immutable blobs. The package defines the two interfaces and the rules every backend
// applies, and holds no backend. A host may pair one backend's streams with another's blobs.
//
// The package imports the standard library alone.
//
// Its exported identifiers:
//
//   - [Streams] appends to, reads, lists, and deletes streams.
//   - [Position] is a place in a stream, and the cursor a read starts after.
//   - [Record] is what a stream holds; [Record.Validate] is the rule for one that can be stored.
//   - [Stored] is a record read back, with its position.
//   - [Blobs] puts, opens, and deletes blobs.
//   - [ValidateName] is the rule for a stream's name and a blob's key, with the limits [MaxName] and
//     [MaxSegment].
//   - [ErrConflict] is the error an append at the wrong position matches.
//   - [ErrNotFound] is the error opening a missing blob matches.
//   - [ErrInvalidName] and [ErrInvalidRecord] are the errors a broken rule matches.
package store

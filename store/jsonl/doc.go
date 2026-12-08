// Package jsonl is the store backend that keeps streams and blobs as files in one directory, which
// several processes may use at once. It needs a local filesystem and a system with flock: Linux,
// macOS, the BSDs, or illumos.
//
// The package imports the standard library and this module's store.
//
// Its exported identifiers:
//
//   - [Open] opens a directory as a store.
//   - [Store] is an open directory: [Store.Streams] is its store.Streams, [Store.Blobs] is its
//     store.Blobs, and [Store.Close] closes both.
//   - [ErrCorrupt] is the error that a stream's damaged file matches.
package jsonl

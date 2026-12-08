// Package memory is the store backend that keeps streams and blobs in the process's memory, for
// tests and for a host that needs nothing to outlive it.
//
// The package imports the standard library and this module's store.
//
// Its exported identifiers:
//
//   - [Streams] is a store.Streams: [Streams.Append], [Streams.Read], [Streams.List], and
//     [Streams.Delete].
//   - [Blobs] is a store.Blobs: [Blobs.Put], [Blobs.Open], and [Blobs.Delete].
package memory

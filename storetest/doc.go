// Package storetest is the conformance suite for store backends: it proves a backend against the
// contracts that store.Streams and store.Blobs document, and asserts nothing they leave open. The
// two run apart, so a backend may implement either one. It also measures a store.Streams, on the
// streams that sessions write.
//
// The package imports the standard library and this module's store.
//
// Its exported identifiers:
//
//   - [RunStreams] proves a store.Streams.
//   - [RunBlobs] proves a store.Blobs.
//   - [BenchStreams] measures a store.Streams, given as a [Backend], on synthetic sessions.
//   - [SessionAppends] returns the appends of such a session.
//
// A backend calls them from its own tests with a function that returns the backend to prove:
//
//	func TestStreams(t *testing.T) {
//		storetest.RunStreams(t, func(t *testing.T) store.Streams { return open(t) })
//	}
//
// It calls BenchStreams the same way, from a benchmark.
package storetest

// Package storetest is the conformance suite for store backends: it proves a backend against the
// contracts that store.Streams and store.Blobs document, and asserts nothing they leave open. The
// two run apart, so a backend may implement either one.
//
// The package imports the standard library and this module's store.
//
// Its exported identifiers:
//
//   - [RunStreams] proves a store.Streams.
//   - [RunBlobs] proves a store.Blobs.
//
// A backend calls them from its own tests with a function that returns the backend to prove:
//
//	func TestStreams(t *testing.T) {
//		storetest.RunStreams(t, func(t *testing.T) store.Streams { return open(t) })
//	}
package storetest

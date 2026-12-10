// Package blob is the store backend that keeps blobs in object storage, through any go-storage
// client: a started storage.Store, a provider's client, or storagetest's Fake. It is a module of its
// own, above the harness.
//
// The package imports the standard library, the harness's store, and go-storage's base package,
// and no provider: the host constructs the client and selects its provider.
//
// Its exported identifiers:
//
//   - [New] returns the [Blobs] over a client.
//   - [Blobs] is a store.Blobs: [Blobs.Put], [Blobs.Open], and [Blobs.Delete].
package blob

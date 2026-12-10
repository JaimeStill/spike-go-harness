// Package postgres is the store backend that keeps streams in PostgreSQL, through the sqlate session
// a host wraps over its pool. It is a module of its own, above the harness.
//
// The package imports the standard library, the harness's store, and sqlate's base module, with its
// migrate and query packages, and no database package, dialect, or driver: the host opens the pool,
// wraps it with its engine's dialect, and owns its lifecycle. The database must be UTF-8.
//
// Its exported identifiers:
//
//   - [New] returns the [Streams] over a session.
//   - [Streams] is a store.Streams: [Streams.Append], [Streams.Read], [Streams.List], and
//     [Streams.Delete].
//   - [Migrations] returns the migration set that creates the tables Streams reads, which a host
//     declares beneath its own.
//   - [Source] names the migration set and prefixes every object it creates.
package postgres

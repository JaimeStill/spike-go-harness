// Package jsonltest holds what several packages' tests share to run over a JSONL store, in the test's
// own process and in others.
//
// The package imports the standard library and this module's store/jsonl.
//
// Its exported identifiers:
//
//   - [Open] opens a directory for one test.
//   - [Child] is what another process does with a store.
//   - [Main] runs a test binary's tests, or one Child of it.
//   - [Command] is the command that runs a Child in a process of its own.
//   - [Output] runs a Child to its end and returns what it printed.
package jsonltest

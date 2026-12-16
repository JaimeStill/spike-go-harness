// Package filetext reads a file's lines and puts its text, and its name, into a tool's result.
//
// The package imports only the standard library.
//
// Its exported identifiers:
//
//   - [NewReader] returns the reader that the others read a file through.
//   - [Binary] reports whether a file is binary.
//   - [Start] moves to the line that a page starts at, and [Copy] copies lines.
//   - [Valid] replaces bytes that aren't valid UTF-8 with [Replacement], and [InvalidNote] says so.
//   - [WholeEnd] drops a character that the end of a cut text splits.
//   - [Label] is a file's name as a result shows it.
//   - [Join] joins a result's parts.
package filetext

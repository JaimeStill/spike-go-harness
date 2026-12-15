// Package compact accounts for the tokens that a session's requests use. It adds up what the session's
// entries record: each model call of an answer, and each other request, such as a handoff's, under the name
// of the model that replied.
//
// The package imports the standard library, go-ai's protocol, and this module's session.
//
// Its exported identifiers:
//
//   - [Totals] are the tokens used, by model; [Totals.Add] adds what entries used.
//   - [Total] returns the totals of some entries, such as an answer's.
//   - [SessionTotal] returns the totals of a whole session, on every branch.
package compact

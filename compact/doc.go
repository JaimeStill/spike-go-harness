// Package compact accounts for the tokens that a session's requests use, and decides what to leave out of a
// context that outgrows its model's window. It adds up what the session's entries record: each model call of
// an answer, and each other request, such as a handoff's, under the name of the model that replied. It
// estimates how many tokens the next model call holds, and chooses which old outputs of function calls to
// clear. An agent stores the choice in the session.
//
// The package imports the standard library, go-ai's protocol, and this module's session.
//
// Its exported identifiers:
//
//   - [Totals] are the tokens used, by model; [Totals.Add] adds what entries used.
//   - [Total] returns the totals of some entries, such as an answer's.
//   - [SessionTotal] returns the totals of a whole session, on every branch.
//   - [Estimate] returns about how many tokens the next model call over a branch holds.
//   - [Settings] say when a context is compacted and how much of it stays; [Settings.Validate] checks them,
//     [Settings.Passed] says whether a context is to be compacted, and [Settings.Clearing] chooses what to
//     clear.
//   - [DefaultReserve] and [DefaultKeep] are the amounts of Settings that leave them out.
package compact

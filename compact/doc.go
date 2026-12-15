// Package compact accounts for the tokens that a session's requests use, and decides what to leave out of a
// context that outgrows its model's window. It adds up what the session's entries record: each model call of
// an answer, and each other request, such as a handoff's, under the name of the model that replied. It
// estimates how many tokens the next model call holds, chooses which old outputs of function calls to
// clear, and chooses which older items to summarize and writes the requests that have a model summarize them.
// An agent sends those requests, and stores each choice in the session.
//
// The package imports the standard library, go-ai's protocol, and this module's session.
//
// Its exported identifiers:
//
//   - [Totals] are the tokens used, by model; [Totals.Add] adds what entries used.
//   - [Total] returns the totals of some entries, such as an answer's.
//   - [SessionTotal] returns the totals of a whole session, on every branch.
//   - [Estimate] returns about how many tokens the next model call over a branch holds.
//   - [Settings] say when a context is compacted and how much of it stays; [Settings.Validate] checks
//     them, [Settings.Limit] is the most tokens a context holds without being compacted, [Settings.Passed]
//     says whether one is to be compacted, [Settings.Clearing] chooses what to clear, [Settings.Summary]
//     what to summarize, and [Settings.ClearingUnread] what to clear as a last resort.
//   - [Summary] is a summary under way: [Summary.Request] returns its next request, [Summary.Take] takes the
//     reply, and [Summary.Checkpoint] returns what to store once it is whole. [Summary.Covers] returns what
//     it stands in place of, and [Summary.Supply] takes a text as the whole summary instead.
//   - [Writer] is the model that writes a summary, and how it is called.
//   - [DefaultReserve] and [DefaultKeep] are the amounts of Settings that leave them out.
package compact

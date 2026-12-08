// Package session keeps conversations in a store. A session is a stream of entries that form a tree:
// the items the model is sent, and beside them what each model call used and the calls an answer
// stopped at. Its current branch is what the model is sent next, and moving to an earlier entry and
// appending starts another branch, so nothing stored is ever lost or rewritten.
//
// The package imports the standard library, go-ai's protocol, and this module's policy and store.
//
// Its exported identifiers:
//
//   - [Sessions] is the sessions a store holds; [Sessions.Create] starts one, [Sessions.Open] opens
//     one that exists, [Sessions.Read] reads its entries after a position, [Sessions.List] lists
//     the sessions or one's children, [Sessions.Origin] says where one came from, and
//     [Sessions.Delete] deletes one with its descendants.
//   - [Session] is an open session; [Session.ID] returns its id, [Session.Position] its position,
//     [Session.Append] adds entries to its current branch, [Session.AppendAt] does so only at a given
//     position, [Session.Move] moves to another entry, [Session.Branch] returns the current
//     branch's entries, [Session.Items] its items, [Session.Waiting] its calls awaiting an answer, and
//     [Session.Unanswered] every call with no output. [Session.Fork] copies a path into a new session,
//     [Session.Child] starts a child, and [Session.Scratch] opens the session's own directory.
//   - [Entry] is one entry of a session.
//   - [Data] is what an entry holds: an [Item], a [Response], or a [Stop].
//   - [Origin] is where a session came from: a [Fork] or a [Child].
//   - [Pending] is a call awaiting a person's decision.
//   - [Item.Clone] and [Pending.Clone] return copies that share no memory.
//   - [Unanswered] returns the function calls in plain items that no output answers.
//   - [ErrUnknownEntry] is the error moving to or forking at an entry the session doesn't hold matches.
//   - [ErrUnanswered] is the error moving to or forking at an entry that would strand a call matches.
package session

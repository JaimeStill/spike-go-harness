// Package session keeps conversations in a store. A session is a stream of entries that form a tree: the
// items the model is sent, and beside them what each model call and each other request used, the calls an
// answer stopped at, where each answer began and ended, each start of a tool, which outputs are cleared and
// which items summarized to save room, and which are pinned against both. Its current branch is what the
// model is sent next, but for what is cleared or summarized, and moving to an earlier entry and appending
// starts another branch, so nothing stored is ever lost or rewritten.
//
// The bytes of images, audio clips, and the artifacts that tools save are kept apart from the entries, in a
// store's blobs, so an open session holds none of them.
//
// The package imports the standard library, go-ai's protocol, and this module's policy, store, and
// store/jsonl, whose blobs are the default ones.
//
// Its exported identifiers:
//
//   - [Sessions] is the sessions a store holds; [Sessions.Create] starts one, [Sessions.Open] opens
//     one that exists, [Sessions.Read] reads its entries after a position, [Sessions.List] lists
//     the sessions or one's children, [Sessions.Origin] says where one came from, [Sessions.Part]
//     returns an entry's image or audio clip whole, [Sessions.OpenArtifact] opens an entry's artifact,
//     and [Sessions.Delete] deletes one with its descendants.
//   - [Session] is an open session; [Session.ID] returns its id, [Session.Position] its position,
//     [Session.Append] adds entries to its current branch, [Session.AppendAt] does so only at a given
//     position, [Session.Move] moves to another entry, [Session.Branch] returns the current branch's
//     entries, [Session.Last] the last of them, [Session.Items] its items, [Session.Waiting] its calls
//     awaiting a decision, and [Session.Unanswered] every call with no output. [Session.Part] returns an
//     entry's image or audio clip whole, and [Session.OpenArtifact] opens an entry's artifact.
//     [Session.Unfinished] reports an answer that began and hasn't ended, and [Session.LastAnswer] returns
//     the last answer's entries, from its first begin. [Session.Fork] copies a path into a new session, and
//     [Session.Child] starts a child. [Session.Scratch] opens the session's own directory, and
//     [Session.ExistingScratch] does so only if it exists.
//   - [Entry] is one entry of a session.
//   - [Data] is what an entry holds: an [Item], a [Response], a [Usage], a [Stop], a [Begin], an
//     [End], a [ToolStart], a [Clearing], a [Checkpoint], or a [Pin].
//   - [Compacted] returns what the model is sent of a branch, with a note in place of each output cleared
//     and a summary in place of the items before the last checkpoint's first, but for those pinned.
//   - [Pinned] returns which entries of a branch its pins keep, a call and its output together, and [Keyed]
//     the pin in force for each key.
//   - [Blob] refers to the bytes of an image or audio clip of an [Item].
//   - [Artifact] is a named file that an [Item], a function call output, came with; [Artifact.Validate]
//     checks its name and its media type.
//   - [Artifacts] numbers the versions of the artifacts of a branch, each an [ArtifactVersion];
//     [ArtifactVersion.Line] is what the model is told of one.
//   - [Outcome] is how an answer ended: [Finished], [Stopped], [Failed], or [Cancelled].
//   - [OpenCall] is a call with no output, and [CallState] how far it got: [NeverStarted], [CutOff], or
//     [Waiting].
//   - [Origin] is where a session came from: a [Fork] or a [Child].
//   - [Pending] is a call awaiting a person's decision, and [Suspended] one its tool suspended.
//   - [Entry.Clone], [Item.Clone], and [Pending.Clone] return copies that share no memory.
//   - [Media] numbers the images and audio clips of a branch, each a [Medium].
//   - [ImageData] returns the media type and the bytes of an image's data URL, checking it.
//   - [Unanswered] returns the function calls in plain items that no output answers.
//   - [ErrUnknownEntry] is the error moving to or forking at an entry the session doesn't hold matches.
//   - [ErrUnanswered] is the error moving to or forking at an entry that would strand a call matches.
//   - [ErrMissingBytes] is the error reading an image, an audio clip, or an artifact whose bytes the
//     store lacks matches.
package session

// Package chat is the lab's chat: the sessions it keeps in the
// store.Streams its host hands it, each session's settings in a directory,
// the answers it runs for them in the background, and one stream of every
// session's events, which its HTTP API serves.
//
// Its exported identifiers:
//
//   - [Service] stores the sessions and runs their answers: [Service.Start]
//     readies it and [Service.Shutdown] cancels the answers, while the host
//     opens and closes the Streams it is given; [Service.List],
//     [Service.Read], and [Service.Create] read and start sessions;
//     [Service.Send] and [Service.Continue] start an answer, and a message
//     sent while one runs waits to join it; [Service.Unsent] reads a
//     session's messages left unsent, whole, each an [Unsent]; [Service.Stop]
//     cancels an answer, and [Service.Decide] resumes one that waits on a
//     person's decisions; [Service.SetSettings] stores a session's
//     [Settings], which its next answer takes; [Service.Branches] lists a
//     session's [Branch]es, [Service.Move] moves it to another, and
//     [Service.Edit] sends a person's message again with other text, its own
//     skill, and the same images and clips, from where its answer began;
//     [Service.Fork] copies a session's path into a new session, and
//     [Service.Delete] deletes one; [Service.Artifacts] lists the artifacts
//     of a session's branch, and [Service.Part] and [Service.Artifact] open
//     the bytes of an image, a clip, or an artifact; [Service.SaveEdit] saves
//     a person's edit of an artifact as its next version, and
//     [Service.SaveCopy] a copy of a version under a new name, each giving
//     what it [Saved], or failing with a [SaveError]; [Service.Page] makes the
//     page that shows an artifact whose type has one, or fails with a
//     [PageError]; [Service.SessionRules] lists the [SessionRule]s in force in
//     a session's own scope, and [Service.Revoke] ends one; [Service.Aliases]
//     lists the models the settings may name, [Service.ListSkills] the skills
//     a message may be sent with, and [Service.Follow] reads the stream.
//   - [Model] is a model alias an answer may call, with whether it takes
//     images and audio clips, and when its session's context is compacted;
//     the media it doesn't take go to the Service's Media, the capability
//     models.
//   - [SkillReports] logs the faults of the skills the Service's answers are
//     given.
//   - [Summary] is a session as the list shows it, in a [State]: [Running],
//     [Waiting], [Unfinished], or [Done], with the [Pending] calls it waits
//     on, the [Queued] messages that wait to join its answer and those left
//     unsent, the [Handoff] under way, the [Usage] of its context and its
//     tokens, and the [Origin] of a fork. [Listing] is the sessions, and
//     [Thread] is one session's items; each carries the cursor the stream
//     resumes after. An [Item] is made of [Part]s, and a call's output carries
//     its outcome: [Ran], [Refused], [Denied], or [User], a person's save, said
//     to be cleared once it is, or [Cleared] alone, and an [ArtifactLink] to
//     each artifact it came with. [Versions] is an artifact with each
//     [Artifact], a version of it, and [File] the bytes of one, or of an image
//     or a clip.
//   - [Event] is one event of the stream, of [TypeUpdated], [TypeStreamed],
//     [TypeDiscarded], [TypeIncomplete], [TypeAppended], or [TypeDeleted],
//     its data a Summary, a [Delta] of [KindText], [KindReasoning], or
//     [KindRefusal], a [Reply], an [Appended] with each [Marker] it places,
//     or the deleted session's id.
//   - [Routes] is the HTTP API, which [Routes.Mount] adds to a group,
//     [Message] the body a message is sent with, its text, up to four images
//     and audio clips, and at most one skill, which the service checks
//     itself, [Decisions] the body of the [Decision]s on the calls a session
//     waits on, [Move], [Edit], and [Fork] the bodies a session is moved, a
//     message edited, and a session forked with, [Copy] the one an artifact is
//     copied with, [ModelList] each [Alias] it lists, [BranchList] the
//     branches, [ArtifactList] a branch's artifacts,
//     [RuleList] a session's rules, [SkillList] each [Skill] and
//     [SkillFault], [UnsentList] a session's messages left unsent, and
//     [Problem] the matcher of its errors, [UnknownCursorType] among them.
//   - [SaveBusyType], [SaveStaleType], [SaveNotOnBranchType],
//     [SaveNameTakenType], [SaveNameType], [SaveRefusedType],
//     [SaveTooLargeType], [SaveNotTextType], [SaveMissingType], and
//     [SaveFaultType] tell the SaveErrors apart.
//   - [ErrEmpty], [ErrTooLong], [ErrSkills], [ErrMedia], [ErrRunning],
//     [ErrWaiting], [ErrUnfinished], [ErrFinished], [ErrNoModel],
//     [ErrUnknownModel], [ErrStopped], [ErrNotWaiting], [ErrDecisions],
//     [ErrNotBranch], [ErrNotMessage], [ErrNotForkable], [ErrUnknownRule],
//     [ErrQueueFull], [ErrNoPart], [ErrNoArtifact], [ErrNoPage],
//     [ErrMissingFile], [ErrCantEdit], and [ErrUnknownCursor] are the errors
//     its calls fail with.
//
// The stream keeps its recent events in memory, the streamed text of the
// replies still streaming included, so a reader resumes from a cursor with
// no gap, within the bounds [Service.Events] and [Service.EventBytes] set.
// Its cursors live as long as the process: a cursor of another process, or
// one the stream no longer keeps the next event of, is refused, and a
// reader then reads the sessions again, each read giving the cursor it
// pairs with.
package chat

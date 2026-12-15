// Package agent runs an answer: it calls the model with a session's items, a system prompt, and
// tools, checks each tool call the model makes against a policy, runs the allowed calls, and calls
// the model again with their outputs, until the model answers without calling a tool, a call of the
// final tool the host may name succeeds, a call waits on a person's decision, or a tool suspends
// its call; a stopped answer resumes with a decision on each such call. An answer waits on the
// background tasks its tools start, and delivers their items to the model. The host sees an answer
// as one sequence of typed events, which it ranges over: the answer's start, the images and audio
// clips a model call withholds from a model that takes none or finds missing, the model's streamed
// events, each repeat of a model call whose reply broke off or couldn't be parsed, the tool calls
// and their results, what the answer stores, each completed turn, each wait on the tasks, each
// task's end, and the answer's end. The answer reads its history from the session and stores there
// what it adds, and an answer whose process died is taken up from there, its open calls settled
// first. A tool's result may hold images, which each request sends in a user message after the
// turn's tool outputs, or, to a model that takes no images, as a note in place of each. It may also
// hold artifacts, which the session stores as named versions and any tool's call can list and open.
// An answer also adds up what it used, by model, across its stops and its restarts. One whose context
// outgrows its model's window clears old tool outputs from it, and then has its model summarize the older
// items, all of which the session keeps. What the host or a trusted tool pins stays in the context whole.
//
// The package imports the standard library, go-ai, and this module's tool, policy, store,
// session, task, hook, and compact.
//
// Its exported identifiers:
//
//   - [Agent] is what answers share: the client, the model, whether it takes images and audio clips, the
//     system prompt, the controls on each model call, the tools' sources, the final tool, the policy,
//     when the context is compacted, the most model calls, repeats of each, reruns of a tool call a
//     crash cut off, and background tasks, and the hooks every answer calls, ahead of each model call,
//     around each tool call, and ahead of each compaction; [Agent.Run] answers a session, [Agent.Resume]
//     continues one whose answer stopped, and [Agent.Await] continues one that waits on background
//     tasks.
//   - [Answer] is one answer's inputs: its session, the new input, and what wakes it as it waits.
//   - [Event] is one event of an answer: [AnswerStart], [MediaWithheld], [ModelEvent], [Repeat],
//     [ToolCall], [ArtifactSaved], [ToolResult], [Appended], [Compacted], [SummaryFailed],
//     [TurnEnd], [Waiting], [TaskEnd], or [AnswerEnd].
//   - [Layer] is how a compaction makes room, as [Compacted] and hook.Compaction have it:
//     [LayerClearing] or [LayerCheckpoint].
//   - [Withheld] is one entry whose images or clips a model call withheld or found missing, as [MediaWithheld]
//     lists it.
//   - [Method] is the method an answer began with: [MethodRun], [MethodAwait], or [MethodResume].
//   - [Turn] is one completed model call and its tools' outputs.
//   - [Result] is how an answer ended.
//   - [Decision] is a person's decision on a pending call.
//   - [ErrMaxCalls] is the error an answer ends with at its most model calls.
//   - [ErrMaxOutputTokens] is the error of a response cut off at its output limit.
//   - [ErrForcingRefused] is the error of an endpoint known to refuse to require a tool call.
//   - [ErrPending] is the error of a run or an await over a session whose calls await a decision.
//   - [ErrNothingPending] is the error of a resume over a session with no such call.
//   - [ErrDecisions] is the error of a resume whose decisions don't match the pending calls.
package agent

package agent

import (
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

// Event is one event of an answer: an AnswerStart, MediaWithheld, ModelEvent, Repeat, ToolCall,
// ArtifactSaved, ToolResult, Appended, Compacted, SummaryFailed, TurnEnd, Waiting, TaskEnd, or AnswerEnd. The
// set is closed: the event types are this package's, and an event is one of them by value. An event is the
// host's own copy: changing it changes neither the answer nor a later event.
type Event interface {
	event()
}

// Method is the Agent method an answer began with.
type Method int

const (
	// MethodRun is Agent.Run.
	MethodRun Method = iota + 1
	// MethodAwait is Agent.Await.
	MethodAwait
	// MethodResume is Agent.Resume.
	MethodResume
)

// AnswerStart is the start of an answer, its first event, of which an answer has one. It is yielded
// once the answer has checked its session and its arguments, before a source is read or anything is
// stored. An answer that ends before then yields its error alone: ErrPending, ErrNothingPending,
// ErrDecisions, the error of a session that can't go on or whose scratch can't be opened, or ctx's
// when ctx is done as the sequence is ranged. How the answer ends follows as an AnswerEnd,
// and an error after it when the answer fails.
type AnswerStart struct {
	// Method is the method the answer began with.
	Method Method
	// Unfinished is whether the answer goes on from an unfinished session, as Agent.Run's "An
	// unfinished session" describes: the session's last answer stored a session.Begin and no
	// session.End, as session.Session.Unfinished says when the answer starts.
	Unfinished bool
}

func (AnswerStart) event() {}

// MediaWithheld is the images and audio clips a model call doesn't send, because the model doesn't take
// their kind, as Agent.Images and Agent.Audio say, or because the session's store lacks their bytes: each
// is sent as a numbered note in its place, as Agent.Run's "Media" describes. It is yielded once the
// call's input is stored, after the last Appended of it, and before the call's first ModelEvent; its
// repeats send the same request and yield no other. A model call that withholds nothing yields none.
type MediaWithheld struct {
	// Call is the model call's place in its answer, from 1, as hook.Hooks.BeforeModel and ModelEvent
	// count it.
	Call int
	// Entries are the entries of the session's current branch that held what was withheld, in the
	// branch's order, each once.
	Entries []Withheld
}

func (MediaWithheld) event() {}

// Withheld is one entry whose images or clips a model call withheld: a session.Item, a message or a
// function call output. A medium of a kind the model doesn't take isn't looked for in the store, so it is
// never counted as missing.
type Withheld struct {
	// Entry is the ID of the entry, as session.Entry has it. The session keeps what was withheld.
	Entry string
	// Images is how many of the entry's images the call withheld because Agent.Images is false.
	Images int
	// Clips is how many of the entry's audio clips the call withheld because Agent.Audio is false.
	Clips int
	// MissingImages is how many of the entry's images the call would have sent, but whose bytes the
	// session's store lacks.
	MissingImages int
	// MissingClips is MissingImages for the entry's audio clips.
	MissingClips int
}

// ModelEvent is one streamed event of a model call, such as a protocol.OutputTextDelta of the
// answer's text. It is yielded as it arrives and is provisional until the reply's Appended, the one that
// holds its session.Response: the session keeps nothing of a reply that a Repeat discards, that fails, or
// that the answer is cancelled before storing.
type ModelEvent struct {
	// Call is the model call's place in its answer, from 1. A repeat of the call keeps it.
	Call int
	// Event is the streamed event.
	Event protocol.Event
}

func (ModelEvent) event() {}

// Repeat is a model call about to be sent again, as Agent.MaxRepeats allows, because its reply broke
// off or the server couldn't parse it. The host discards every ModelEvent of the call yielded so
// far, a protocol.ResponseFailed included, of which there may be none: the events that follow are a
// new reply's, from its protocol.ResponseCreated. The request is sent once the loop body has handled
// the Repeat, so a body that waits delays it.
type Repeat struct {
	// Call is the model call's place in its answer, from 1, the Call of the ModelEvents to discard.
	Call int
	// Cause is why the call is repeated. A broken stream's is go-ai's error, which matches
	// io.ErrUnexpectedEOF, and os.ErrDeadlineExceeded too when the stream was silent for
	// ai.Options.StreamIdleTimeout. A parse error's holds the server's message and doesn't match
	// io.ErrUnexpectedEOF; when the server replied with a 500, errors.As finds its *ai.APIError.
	Cause error
}

func (Repeat) event() {}

// ToolCall is a function call the model made, about to be carried out: the reply that holds it is stored,
// the reply's calls ahead of it are carried out, and its policy check comes next. A call that Agent.Resume
// decides or an answer settles in an unfinished session has none.
type ToolCall struct {
	// Entry is the ID of the call's entry, as session.OpenCall's Entry has it.
	Entry string
	// Call is the function call as its Turn holds it.
	Call protocol.FunctionCall
}

func (ToolCall) event() {}

// ArtifactSaved is an artifact that a tool's result held, once its session stores it with the call's output.
// One is yielded for each artifact of the result, in the result's order, after the Appended that holds the
// output and before the output's ToolResult.
type ArtifactSaved struct {
	// Artifact is the version stored: its Entry is the ID of the output's entry, and its Version is the one
	// session.Artifacts gives it on the session's current branch. session.Session.OpenArtifact opens its
	// bytes.
	Artifact session.ArtifactVersion
}

func (ArtifactSaved) event() {}

// ToolResult is a function call and its output, once its tool has run or the call is refused, denied, or
// found interrupted. It follows the Appended that holds the output, and an ArtifactSaved for each artifact
// that came with it. A call awaiting a decision, a suspended call, and a call that an answer closes as it
// fails or is cancelled have none.
type ToolResult struct {
	// Entry is the ID of the call's entry, as session.OpenCall's Entry has it.
	Entry string
	// Call is the function call.
	Call protocol.FunctionCall
	// Output is the output the model reads.
	Output protocol.FunctionCallOutput
}

func (ToolResult) event() {}

// Appended is what the answer just stored in its session: one of the steps that Agent.Run's "The
// session" and "Calls" describe. One follows each append that stores something. Once the host leaves
// the loop or ctx ends, no Appended is yielded, neither for the append under way nor for a tool's
// output and the session.End that follow, and their entries are stored all the same: Answer.Session
// holds them, and session.Sessions.Read yields them after the last Position the host saw.
type Appended struct {
	// Entries are the stored entries, in order; there is at least one. Their images and clips are without
	// the bytes session.Item's Blobs refers to, which session.Session.Part returns, and their Artifacts
	// without Data, which session.Session.OpenArtifact opens.
	Entries []session.Entry
}

func (Appended) event() {}

// Layer is how a compaction makes room in the context.
type Layer string

const (
	// LayerClearing clears old outputs of function calls, as a session.Clearing records.
	LayerClearing Layer = "clearing"
	// LayerCheckpoint puts a summary in place of the older items, as a session.Checkpoint records.
	LayerCheckpoint Layer = "checkpoint"
)

// Compacted is a compaction of the context, once the session stores it, as Agent.Run's "Compaction"
// describes. One follows the Appended of each, ahead of the call's hooks and its first ModelEvent, and a
// model call may have several. A context past its limit with nothing to make room with has none.
type Compacted struct {
	// Layer is how the compaction made room.
	Layer Layer
	// Before is how many tokens the model call held before this compaction, as compact.Estimate returns
	// them: most of it is as the endpoint reported, unless the context was already compacted since.
	Before int
	// After is how many it holds after, an estimate of the whole call. Being counted otherwise than Before,
	// it may even be more.
	After int
}

func (Compacted) event() {}

// SummaryFailed is a summary of the older items that couldn't be written, as Agent.Run's "Compaction"
// describes. The session stores nothing of it, and the answer goes on to the model call with the context it
// has. The next model call tries again, if its context is still past the limit.
type SummaryFailed struct {
	// Call is the place in its answer, from 1, of the model call that the summary was to make room for.
	Call int
	// Cause is why the summary failed: the error of its last request, once Agent.MaxRepeats allows no
	// other, with the endpoint's *ai.APIError in it when the endpoint gave one; ErrMaxOutputTokens, wrapped,
	// when its reply was cut off at the output limit; or an error that says that the reply was otherwise
	// incomplete, a refusal, or empty.
	Cause error
}

func (SummaryFailed) event() {}

// TurnEnd is a completed turn, after the Appended and the ToolResult of its last append and before the
// next model call. A turn has one, however many appends stored it.
type TurnEnd struct {
	// Turn is the completed turn.
	Turn Turn
}

func (TurnEnd) event() {}

// Waiting is the start of a wait on the answer's background tasks: the model answered with no tool
// calls while tasks run, Agent.Await started its tasks, or a model-call hook started some and added
// nothing to an unfinished session whose answer had nothing left to do.
type Waiting struct {
	// Running is how many tasks ran as the wait started. The end of one of them may be yielded
	// ahead of the Waiting.
	Running int
}

func (Waiting) event() {}

// TaskEnd is the end of a background task. It is yielded as soon as the loop body is free, whatever
// the answer is doing, and before the Appended that stores its items.
type TaskEnd struct {
	// ID is the id task.Start was given.
	ID string
	// Items are the items the task returned; empty when it returned none.
	Items []protocol.Item
}

func (TaskEnd) event() {}

// AnswerEnd is the end of an answer that had an AnswerStart, its last event, once its session.End is stored
// or has failed to be and nothing of the answer runs. When the answer fails or is cancelled, the sequence's
// error follows it. It is yielded even once ctx is done, but not when the host left the loop, or for a
// panic, which is raised instead.
type AnswerEnd struct {
	// Outcome is session.Finished or session.Stopped when no error follows, and session.Failed or
	// session.Cancelled when one does. It is the stored session.End's, unless the answer was cancelled, or
	// its End's append failed, after that.
	Outcome session.Outcome
	// Result is how the answer ended; zero when it failed or was cancelled.
	Result Result
	// Usage is what the answer used, by model: each model call of it, each request that wrote a summary its
	// session stores, and each request its hooks report, since it began, as session.Session.LastAnswer has
	// it. An answer that goes on from a stop or from a process that died counts what was used before that
	// too, and a stopped one's is what it used so far. It counts what is stored, so a reply that failed or
	// broke off isn't in it.
	Usage compact.Totals
}

func (AnswerEnd) event() {}

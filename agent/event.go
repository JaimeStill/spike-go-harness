package agent

import (
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

// Event is one event of an answer: a ModelEvent, Repeat, ToolCall, ToolResult, Appended, TurnEnd,
// Waiting, TaskEnd, or AnswerEnd. The set is closed: the event types are this package's, and an
// event is one of them by value. An event is the host's own copy: changing it changes neither the
// answer nor a later event.
type Event interface {
	event()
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
	// Call is the function call as its Turn holds it.
	Call protocol.FunctionCall
}

func (ToolCall) event() {}

// ToolResult is a function call and its output, once its tool has run or the call is refused, denied, or
// found interrupted. It follows the Appended that holds the output. A call awaiting a decision, a
// suspended call, and a call that an answer closes as it fails or is cancelled have none.
type ToolResult struct {
	// Call is the function call.
	Call protocol.FunctionCall
	// Output is the output the model reads.
	Output protocol.FunctionCallOutput
}

func (ToolResult) event() {}

// Appended is what the answer just stored in its session: the items ahead of a model call, or its
// session.Begin alone ahead of a first one with no items; a complete reply, its items and its
// session.Response, before any of its tools run; one step of a call, its session.ToolStart, its
// output, or a session.Stop; or the answer's session.End, after the outputs of any calls it closes,
// just before the AnswerEnd, error, or panic that ends the sequence. The answer's first starts with
// its session.Begin, and the last turn's last may end with the End. One follows each append that
// stores something. Once the host leaves the loop or ctx ends, no Appended is yielded, neither for
// the append under way nor for a tool's output and the End that follow, and their entries are stored
// all the same: Answer.Session holds them, and session.Sessions.Read yields them after the last
// Position the host saw.
type Appended struct {
	// Entries are the stored entries, in order; there is at least one.
	Entries []session.Entry
}

func (Appended) event() {}

// TurnEnd is a completed turn, after the Appended and the ToolResult of its last append and before the
// next model call. A turn has one, however many appends stored it.
type TurnEnd struct {
	// Turn is the completed turn.
	Turn Turn
}

func (TurnEnd) event() {}

// Waiting is the start of a wait on the answer's background tasks: the model answered with no tool
// calls while tasks run, Agent.Await started its tasks, or Answer.Before started some and added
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

// AnswerEnd is the end of an answer that doesn't fail, once its session.End is stored and nothing of
// the answer runs.
type AnswerEnd struct {
	// Result is how the answer ended.
	Result Result
}

func (AnswerEnd) event() {}

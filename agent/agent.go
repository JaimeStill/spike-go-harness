package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"sync/atomic"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

// ErrMaxCalls is the error an answer ends with once it has made its most model calls and would go
// on: the last of them called tools, or background tasks still run or have items to deliver. It is
// wrapped, matched with errors.Is.
var ErrMaxCalls = errors.New("agent: the answer reached its most model calls")

// ErrPending is the error Agent.Run's or Agent.Await's answer ends with, wrapped, when a call waits
// on the session's current branch: the model can't be called until Agent.Resume decides the call.
var ErrPending = errors.New("agent: the session holds calls awaiting a decision")

// ErrMaxOutputTokens is the error an answer ends with, wrapped, when a model call's response was cut
// off at its output limit, Agent.MaxOutputTokens or the endpoint's own: its reason is the spec's
// max_output_tokens, or max_tokens, which some endpoints report. A response incomplete for another
// reason, such as a content filter or a full context window, doesn't match it.
var ErrMaxOutputTokens = errors.New("agent: the response reached its most output tokens")

// ErrForcingRefused is the error an answer with an Agent.FinalTool ends with when the endpoint is
// known to refuse a request that requires a tool call: the Client's format declares the refusal,
// before anything is sent, or the endpoint replies with the error code UnsupportedToolUse. It is
// wrapped with the original error, a *format.UnsupportedError or an *ai.APIError, which errors.As
// finds. The request isn't sent again without the requirement. An endpoint's refusal in any other
// form doesn't match it.
var ErrForcingRefused = errors.New("agent: the endpoint refuses to require a tool call")

// Agent is what one answer after another shares. Client, Model, and a positive MaxCalls are
// required; every other field's zero value leaves its part out.
type Agent struct {
	// Client sends the model calls. It is required.
	Client *ai.Client
	// Model names the model to call. It is required.
	Model string
	// Instructions is the system prompt, sent with every model call.
	Instructions string
	// Reasoning sets how much the model reasons and whether it summarizes its reasoning, for every
	// model call. An empty Effort or Summary is left to the endpoint.
	Reasoning protocol.ReasoningParam
	// MaxOutputTokens is the most tokens each model call generates, reasoning included. Zero leaves
	// it to the endpoint, which go-ai's Messages format refuses, as that API requires a limit.
	MaxOutputTokens int
	// ParallelToolCalls says whether the model may make several tool calls in one response, for
	// every model call. Nil leaves it to the endpoint. Run, Resume, and Await copy its value.
	ParallelToolCalls *bool
	// Images declares that the model takes images, as Run's "Media" describes: true sends the
	// images of the session's items, a person's and a tool's, and false sends a note in place of
	// each and yields a MediaWithheld. The session keeps them either way.
	Images bool
	// Audio declares that the model takes audio clips, as Images does images: true sends the
	// protocol.InputAudio parts of the session's messages, and false withholds them.
	Audio bool
	// Trusted are the sources whose tools' declarations the host vouches for: the policy sees them
	// as a call's Facts, a ReplaySafe tool's call can run again after a crash, as MaxReruns allows, and a
	// tool's Collect is called for a call that a crash cut off. The outputs of a tool that declares
	// KeepOutput aren't cleared, and one whose tool.Result has a Pin is pinned, as Run's "Compaction" and
	// "Pins" describe.
	Trusted []tool.Source
	// Untrusted are the sources whose tools' declarations are claims alone: the policy sees them as
	// a call's Hints, none lets a call run again after a crash, keeps its output, or pins it, and no tool's
	// Collect is called.
	Untrusted []tool.Source
	// FinalTool names the tool whose successful call ends the answer, as Run describes. It is the
	// Name of a tool one of the sources offers. With it, every model call requires the model to call
	// a tool, any of those offered; empty leaves that to the model.
	FinalTool string
	// Policy decides each tool call's effect; nil is policy.Default.
	Policy policy.Policy
	// Compaction says when the session's context is compacted and how much of it stays, as Run's
	// "Compaction" describes. Its Window is that of Model. With a zero Window nothing is compacted, and
	// the context is sent whole, however long. Run, Resume, and Await panic when its Validate returns an
	// error.
	Compaction compact.Settings
	// MaxCalls is the most model calls one answer makes. The calls after a wait count, and neither the
	// repeats MaxRepeats allows nor the requests that write a summary do. It is required to be positive.
	MaxCalls int
	// MaxRepeats is the most times each model call is repeated, as Run describes, whatever the
	// causes: at 2, one call sends up to 3 requests, the Client's own retries aside. It limits the
	// repeats of each request that writes a summary in the same way. Zero repeats none.
	MaxRepeats int
	// MaxReruns is the most times a tool call that a crash cut off is run again, as Run's "Reruns"
	// describes, counted from the call's last session.Stop: at 2, one call runs up to 3 times. Zero
	// reruns none. It doesn't limit a tool's Collect.
	MaxReruns int
	// MaxTasks is the most background tasks one answer runs at once, the limit task.Start holds it
	// to. Zero sets no limit.
	MaxTasks int
	// Hooks are the hooks of every answer, Run's, Resume's, and Await's, called at each point in
	// list order, as hook.Hooks describes. Each hook.Hooks.BeforeModel is called ahead of each model
	// call, as Run's "The model-call hooks" describes, and each hook.Hooks.BeforeTool and
	// hook.Hooks.AfterTool around each tool call, as its "The tool-call hooks" describes, and each
	// hook.Hooks.BeforeCompact ahead of each compaction, as its "The compaction hook" describes. An answer
	// that needs other hooks runs on a copy of the Agent. Run, Resume, and Await copy the list. Nil
	// calls none.
	Hooks []hook.Hooks
}

// Answer is one answer's inputs. Session is required.
type Answer struct {
	// Session is the session to answer, which Run's "The session" describes the use of. It is
	// required.
	Session *session.Session
	// Input is the new input, such as a person's message, stored ahead of the answer's first model
	// call and its hooks. Its items are copied. An answer that ends before then, as one does that
	// stops at a call it settled, stores none of Input, and the host gives it again. Once stored it is
	// the session's: after a model-call hook or a model call fails, the host runs again with no Input,
	// or first takes the session back before it with session.Session.Move, such as when the model
	// can't be sent it. Empty adds none.
	Input []protocol.Item
	// Pins pin some of Input, as Run's "Pins" describes, and are stored with it. The host gives them with Input
	// each time, and leaves them out with it. Empty pins none.
	Pins []hook.Pin
	// Wake wakes the answer while it waits on its background tasks: once it receives, the answer
	// calls the model-call hooks and the model. The answer takes a waiting wake ahead of each round
	// of those hooks, so a wake sent while it doesn't wait is spent on the next; a channel of
	// capacity one, sent to without blocking, holds one wake. A wake doesn't keep an answer with no
	// running task from ending. Nil wakes the answer only at a task's end.
	Wake <-chan struct{}
}

// Run answers in.Session as a sequence of events. It calls the model with the items of the
// session's current branch and in.Input, checks each tool call the model makes against the policy,
// runs the allowed ones, and calls the model again with their outputs, until the model answers with
// no tool calls and no background task is left to wait on, a call of Agent.FinalTool succeeds, a
// call asks for a person's decision, or a tool suspends its call with tool.ErrSuspend. When calls
// ask or are suspended, the turn's other calls still run, and the answer stops once its turn is
// yielded, the asked calls in its Result's Pending and the suspended ones in its Suspended. Resume
// takes them up.
//
// # Events and errors
//
// Each pair holds an event or an error, never both. The first event is AnswerStart, unless the answer
// ends before it begins, as AnswerStart says. The last event of an answer that had one is AnswerEnd, with
// its Result and what the answer used; when the answer fails or is cancelled, one error follows it. The
// sequence is lazy: nothing runs, and the session isn't read, until it is ranged. It is also
// single-use: ranging over it again yields an error alone, and runs and stores nothing.
//
// The answer can end with ErrPending, before a source is read, and with ErrMaxCalls, ErrMaxOutputTokens, and
// ErrForcingRefused. It ends with an error when the session's scratch can't be opened, the branch of a session
// that isn't unfinished holds a call that has no output and doesn't wait, as session.Session.Unanswered says, a
// source can't be read, a tool's name is offered twice, or no source offers Agent.FinalTool, all before the
// first model call or tool run. It also does when an append fails, a hook or the policy fails, the input or a
// hook's items hold a call they don't answer, as "The model-call hooks" describes, a pin of theirs isn't
// allowed, as "Pins" describes, or a model call fails and isn't repeated, or its response is failed or
// incomplete. A model call that doesn't complete has no TurnEnd.
//
// # The session
//
// The answer stores what it adds to the session. Its first append starts with a session.Begin, and
// its last ends with a session.End, so session.Session.Unfinished is true in between. The Begin is
// stored before the first model call is sent, in an append of its own when there is nothing else to
// store. An answer that ends with no model call and nothing else to store stores neither, except as "An
// unfinished session" describes. Each turn is stored in steps:
//
//   - Ahead of the call and its hooks, the items of the background tasks that ended, then in.Input on the first
//     call with a session.Pin for each of in.Pins, in one append. The session.Item of each of in.Input has
//     Input.
//   - Then, when the context is past its limit, each compaction that "Compaction" describes, in an append
//     of its own: a session.Clearing, or a session.Checkpoint with the session.Usages of its summary.
//   - As each model-call hook returns, its items, a session.Pin for each of its pins, and a session.Usage for
//     each hook.Usage, in an append of their own, before the next hook runs. A hook or a call that then fails
//     loses nothing stored by then, and running again with no Input sends it once. When no step ahead of the
//     call has any, nothing is stored but the Begin, if it isn't yet, once the hooks have run.
//   - Once the reply is complete, before any of its tools run, the reply's items and a
//     session.Response, in one append. Until then nothing of the reply is stored, and the ModelEvents
//     yielded so far are provisional: a call that fails, or an answer cancelled before that append,
//     leaves none of them in the session.
//   - Then each of the reply's calls, one at a time and in order, as "Calls" describes. An output whose tool
//     pins it has a session.Pin of its call after it, in its append.
//
// Each append is stored whole or not at all, and an Appended with its entries follows it, unless the
// answer was cancelled. Once an append has started, neither leaving the loop nor the end of ctx cuts
// it off.
//
// The End's outcome is session.Stopped when the answer stops at asked or suspended calls, and
// session.Finished when it ends with any other Result. It is session.Cancelled when the answer breaks
// off once ctx is done or the loop was left, whatever else went wrong, and session.Failed when it fails
// or panics otherwise.
//
// The End shares the last turn's last append, which is the reply's own when it made no calls, if that
// append settles how the answer ends, no task runs then, and no task's items wait to be delivered. The
// append settles it when the answer stops or finishes there, and when it fails there in one of two ways:
// the reply calls no tool though Agent.FinalTool is set, or the turn is the last that Agent.MaxCalls
// allows and the model is owed another call. Otherwise the End has an append of its own, once the tasks
// have ended. When the answer fails, panics, or is cancelled, that append starts with the outputs of the
// calls it closes, as "Calls" describes. A failed answer's End has its Appended ahead of the error or
// the panic; a cancelled one's has none. An answer cancelled after its End was stored stores no other,
// so the End keeps its outcome, though the answer ends with ctx's error.
//
// A task started once a Finished End is stored, from a ctx that a tool or a hook kept past its return,
// can still make the answer go on as "Background tasks" says. Another Begin is then stored as the first
// was, and another End.
//
// From its start to its end, the answer expects to be the only one to change the session. When anything
// else does, through the same Session or another, in this process or not, the answer's next append
// stores nothing, the answer ends with an error matching store.ErrConflict, and it stores nothing more,
// so two answers at once on one session don't both go on. A change made as the model streams is found at
// the reply's append, before any of its tools run; one made as a tool runs is found once the tool
// returns, and its output isn't stored. The answer also checks for a change before it settles the first
// of a session's open calls, and ahead of each model call, even with nothing to store. Reading the
// session and starting a fork or a child from it change nothing. A host that pins an entry appends its
// session.Pin while no answer runs.
//
// When an append fails for another reason, the answer ends with its error, and the entries may be stored
// all the same, as session.Session says. A tool whose call or session.ToolStart can't be stored doesn't
// run. By the time the append of a tool's output fails, on a conflict included, the tool has run, and
// the session holds its ToolStart. Unless something answers the call, as the End's append below does,
// the next answer finds it cut off, and runs it again only as "Reruns" describes.
//
// After such a failure the answer still tries to store a Failed or Cancelled End, unless it has stored
// no Begin and has no call to close. The End is stored only if the failed entries weren't. If they
// were, it conflicts: the answer's error matches store.ErrConflict beside the append's own, and
// in.Session is stale. The host then opens the session again, and its Unfinished says whether the
// failed entries held an End. When the first append failed and there was no call to close, only opening
// it again tells whether its Begin was stored, which leaves the session unfinished.
//
// When an End can't be stored, the error of an answer that had succeeded matches the store's, and the
// error of one that failed or was cancelled matches both its own cause and the store's. A panic is
// raised as it was, and a host that left the loop gets no error: in.Session is then still unfinished.
//
// # An unfinished session
//
// An answer whose process died leaves its session unfinished, and Run goes on from what is stored. An
// answer still running elsewhere leaves the same, and going on from it makes the two conflict, so the
// host runs one at a time. That holds inside a tool too: an answer that a tool runs on its own call's
// session finds that call cut off. It settles the call, and where "Reruns" allows starts the same tool
// again inside itself, which may run another such answer, until the call reaches Agent.MaxReruns. A tool
// that has a Collect must not run such an answer, whose Collect could wait on the run it is inside.
//
// Run first settles the calls with no output, in order and ahead of any new input. While one of them
// waits, it ends with ErrPending instead and settles none. A call that never started is checked as a new
// one is, and runs, is refused or denied, or is asked. A call that was cut off as its tool ran has its
// result collected when "Collecting" allows it, is run again when "Reruns" does, and is otherwise
// answered as interrupted. When a call is asked or suspended, the answer stops once the others are
// settled, with no model call, and in.Input isn't stored. Otherwise the model is called.
//
// The answer that died may have had nothing left to do, in two ways:
//
//   - Its Agent.FinalTool had succeeded: the branch holds a successful output of it just after the call's
//     session.ToolStart, or after the session.Begin of an answer that collected it, in the last turn and
//     with no session.Stop or session.End since. The answer ends with that call as its Result's Final. An
//     output the host appended for a call that never started isn't the tool's success.
//   - Its last reply was complete: the current branch's last entry is its session.Response, any
//     session.Usage, session.Clearing, session.Checkpoint, and session.Pin after it aside, and it made no
//     calls. The answer ends with an empty Result. With an Agent.FinalTool, it fails instead, as an answer
//     does at a reply with no tool call.
//
// Neither holds when the branch's last entry, those aside too, is a session.Begin: the answer that died had
// gone on to a model call with no new input, and the model is called again.
//
// When there were calls to settle and the final tool had succeeded, the answer ends so once no call is
// open, whatever the new input. With none to settle, the model is called for new input: in.Input, the
// hooks' items, or those of tasks. With no new input, the answer waits for any tasks that a hook started,
// as it does after a reply, and calls the hooks again for the first model call if a wake comes. If that
// brings no input either, it stores a Begin and an End in one append, and ends. A hook's usage with no
// items is no input, and is stored ahead of that Begin. The session is then no longer unfinished, and
// running again calls the model.
//
// # Collecting
//
// A call that was cut off, and whose tool as the sources offer it now has a Collect, is never run again,
// whatever "Reruns" says. When the tool's source is one of Agent.Trusted, Collect is called instead, with
// the arguments and the run key of the call's last session.ToolStart, and the tool's Normalize doesn't run.
// An untrusted tool's Collect is never called, and its call is answered as interrupted.
//
// The policy is checked first. An ask counts as approved, since the call was allowed or approved when it
// started. When the policy now denies the call, Collect is called with a ctx that is already done, so that
// it ends work that still goes on, and the call is answered as interrupted whatever it returns.
//
// What Collect returns counts as what a run returns. A result is the call's output, and a success when the
// tool is Agent.FinalTool, and an error is sent to the model. A tool.ErrSuspend suspends the call, and
// approving it then starts the tool anew, with a new run key. A tool with nothing to collect returns
// tool.ErrInterrupted. When the answer is cancelled meanwhile, a result is still stored, and after an error
// the call is closed as a cancelled one that may have run.
//
// No session.ToolStart is stored, and none of Agent.MaxReruns is used. So an answer that is cut off as it
// collects leaves the call as it found it, and the next collects it again, any number of times. Nothing
// keeps two answers on one session from collecting a call at the same time, and only one stores its output:
// the other ends with an error matching store.ErrConflict.
//
// # Reruns
//
// A call that was cut off and whose tool has no Collect is run again when all of these hold:
//
//   - Its tool, as the sources offer it now, declares tool.Facts.ReplaySafe. ReadOnly alone isn't enough.
//   - The tool's source is one of Agent.Trusted.
//   - The call has been run again fewer than Agent.MaxReruns times since the last session.Stop that lists
//     it, or since it was made. The runs are counted by their session.ToolStarts, so a rerun that is cut
//     off too counts.
//   - The policy, checked once the others hold, doesn't deny the call. An ask counts as approved, since
//     the call was allowed or approved when it started.
//
// A rerun has the arguments and the run key of the ToolStart before it, which its own ToolStart repeats,
// and the tool's Normalize doesn't run. From there it is carried out as a first run is, however it ends.
// A call approved after a Stop starts over, with a new key and none of its reruns used.
//
// Any other cut-off call with no Collect isn't run, and its output is {"error": "the call was interrupted
// and may have run"}, when the policy now denies it too, since its first run may have acted. When a
// trusted, replay-safe tool's call has used up a MaxReruns above zero, the policy isn't asked, and the
// output says how often the call was cut off: {"error": "the call was interrupted 3 times and may have
// run"}. The answer goes on either way.
//
// # Calls
//
// Every call is carried out and stored the same way, one at a time: a reply's, and those an answer
// settles, which Resume decides and "An unfinished session" describes. A session.ToolStart is stored just
// before a tool runs, with the arguments and the run key its tool.Call has, and the tool runs only if
// that append succeeds. The key is new, except on a rerun. Then its output is stored, or a session.Stop
// when it suspends the call. A call that is collected, interrupted, refused, or denied stores its output
// alone, and an asked call a Stop, as does one that its Collect suspends. Each of these is an append of
// its own, so a call whose tool runs has two, and any other has one. The tool-call hooks run around
// each call, as "The tool-call hooks" describes.
//
// A reply's call has its ToolCall first, after the Appended of the reply and once the calls ahead of it
// are carried out; a settled call has none. An output's ToolResult follows its append's Appended, and an
// ArtifactSaved for each artifact stored with it. One TurnEnd follows the turn's last append, that of the
// settled calls included.
//
// Each of these outputs and Stops names its call by entry, as a ToolStart does, so calls that share an
// id, or are alike in everything, stay apart. A Stop lists every call that waits by then, in the order
// the branch holds them: the one that comes to wait there, and those that waited before it, the calls
// Resume has yet to settle included. The turn's last Stop therefore lists every call the turn leaves
// waiting. In a Resume it may also list calls that were settled after it, which
// session.Session.Waiting leaves out.
//
// What a tool did is stored even when the answer was cancelled as it ran, when it succeeded or suspended
// its call. An answer that fails, panics, or is cancelled closes the calls it leaves with no output,
// except those that wait, which go on waiting: the append of its End first holds an output for each,
// with no ToolResult. The output of a call that started says that it failed or was cancelled and may have
// run, and that of one that never did says that it didn't run. Neither holds an error's text or a panic's
// value.
//
// That holds from the first call an answer settles in an unfinished session, even when it breaks off
// there with nothing stored yet, such as when the policy fails: a Begin, the outputs, and the End are
// then one append, and the next answer doesn't take up those calls again. Two kinds of answer store
// nothing and leave the session as it was: one that ends before it settles the first call, because it
// was refused, a source couldn't be read, in.Session was out of date, or it was cancelled by then; and
// one that breaks off with nothing stored while every open call waits, such as when the policy fails at
// the first call Resume approved.
//
// # The scratch
//
// The answer opens the session's scratch as it starts, which each tool.Call carries, and closes it
// once the answer's background tasks and cleanups have ended, however the answer ends.
//
// # Repeats
//
// A model call whose stream started and then broke is sent again, up to Agent.MaxRepeats times: its
// connection dropped, it ended before its terminal event, or it was silent for the Client's
// ai.Options.StreamIdleTimeout. A Repeat is yielded ahead of each repeat, and the same request is
// sent, the hooks' changes included: no hook is called again, and nothing of the broken reply enters
// the turn or the session. Background tasks run on, and the items of one that ends meanwhile wait for
// the next model call. Once no repeat is left, the answer ends with the last failure's error, wrapped.
//
// A parse error is repeated the same way, under the same limit: llama.cpp reports that the model's
// output doesn't match the format it expected, in a 500 or in a stream that had started. The
// request then ends with one added user message, which says the last reply couldn't be parsed and
// asks for another; nothing else in it changes, the tool choice included. Later repeats of the same
// model call keep the message, whatever their cause. No Turn, no other model call's input, and no
// session holds it.
//
// No other failure is repeated. One before the stream starts is left to the Client's
// ai.Options.Retry, which applies to a repeat's request as to any other. The caller's own deadline or
// cancellation ends the answer, as does the http.Client's Timeout, which bounds a whole reply however
// steadily it streams: that error names the timeout and points to StreamIdleTimeout, which bounds
// only silence.
//
// # Compaction
//
// A session's whole context is sent with every model call, so a long one outgrows its model's window. With
// an Agent.Compaction whose Window isn't zero, the answer checks the context ahead of each model call, once
// its input is stored and before its hooks, and compacts one that compact.Settings.Passed says is past its
// limit. The size is compact.Estimate's: what the last reply reported and what was stored since, or an
// estimate of the whole call, Agent.Instructions and the tools included, from a compaction until a reply
// reports again. What the hooks then add or change isn't checked until the next call. An answer that has
// nothing left to send isn't compacted, though a hook may then add what makes it call the model.
//
// There are two ways to make room, each taken only while the context is still past its limit:
//
//   - Clearing. The old outputs that compact.Settings.Clearing chooses are cleared: those before the newest
//     tokens that Compaction keeps, but for the pinned ones, the ones the model hasn't read, the ones a hook
//     or the host added, and those whose session.Item has KeepOutput. All are cleared by one
//     session.Clearing, so an endpoint's prompt cache starts over once.
//   - A checkpoint. The items before the newest tokens kept are summarized, as compact.Settings.Summary
//     chooses them, and one session.Checkpoint holds the summary, with the 100 newest files of the session's
//     scratch and how many more there are. A later checkpoint's summary covers the one before it. The pinned
//     ones among the items aren't summarized, and follow the summary word for word.
//
// An output has KeepOutput when its tool, as the sources offered it when the output was stored, declares
// tool.Facts.KeepOutput and its source is one of Agent.Trusted. The output then keeps it, whatever the sources
// later offer or declare, so it isn't cleared by an answer that doesn't offer the tool either.
//
// When neither is enough, or there was nothing to summarize, a second session.Clearing clears the outputs
// before the newest tokens kept that the model hasn't read, with the same exceptions otherwise. Each is
// stored in an append of its own, and a Compacted follows its Appended. With nothing to clear or to
// summarize, nothing is stored, and the context is sent as it is, past its limit. An endpoint that refuses a
// request as too long fails the answer with its error, as any failed model call does.
//
// From then on every request on the branch, the one that the hooks see first, holds what session.Compacted
// returns. In place of each cleared output, its images included, is the note "[output cleared to save room:
// the call can be made again if its result is needed]", with the output's lines about its artifacts. In
// place of the items summarized is one user message with the summary, which says what it is, and which
// lists the scratch files. The session keeps every item, and every image and clip its number. Nothing is
// cleared or summarized on a branch that goes on from before the compaction, and a fork copies each with the
// rest.
//
// # Pins
//
// What session.Pinned returns for the session's branch is pinned: the entries that its session.Pins in force
// name, a call and its output together, with the reasoning that led to the call. It is never cleared, and comes
// after the summary of each checkpoint that its Pin precedes and is in force at, once, in the branch's order
// and before the items kept. It counts in every size above, so when what is pinned and what is kept are past
// the limit by themselves, no summary is written, and the context is sent as it is once there is nothing to
// clear.
//
// A Pin with no key is in force for good, and one with a key until a later Pin on the branch has the same key,
// whoever pinned each. What the earlier one kept stays in the context until the next compaction, which clears or
// summarizes it as it does any other item. A branch that goes on from before the later Pin has the earlier one in
// force. session.Keyed returns the one in force for each key.
//
// Each of these pins, and the model can't:
//
//   - A host, by appending a session.Pin with session.Session.Append, before an answer or after it, or by giving
//     in.Pins, whose items are those of in.Input.
//   - A model-call hook, with the hook.Added that it returns.
//   - A tool whose source is one of Agent.Trusted, with the Pin of the tool.Result that its run or its collect
//     returns. The output is pinned whatever hook.Hooks.AfterTool leaves of it. A result with no Pin isn't
//     pinned, nor is an error, and the Pin of an untrusted source's tool is ignored.
//
// An item and its Pin are stored in one append, so a crash leaves both or neither. The answer fails at a pin
// among in.Pins or a hook's that hook.Pin doesn't allow, and stores none of what it came with. A tool's Pin that
// tool.Pin says isn't valid makes the call's output an error, as any result that can't be stored does.
//
// # Summaries
//
// Agent.Model writes a summary through Agent.Client, with Agent.Reasoning and Agent.MaxOutputTokens, in as
// many requests as compact.Summary says the history takes. They offer no tools and hold no images or clips,
// no hook runs on them, Agent.MaxCalls doesn't count them, and no ModelEvent holds what they reply. Each is
// repeated as "Repeats" describes a model call, with no Repeat. Once the summary is whole, its
// session.Checkpoint and a session.Usage for each of its requests are stored in one append. An answer whose
// process dies before then leaves nothing of it, and the next answer compacts again.
//
// A summary fails when one of its requests does and isn't repeated, or when a reply is cut off, refuses, or
// is empty. Nothing of it is then stored, the usage of its other requests included. The answer yields a
// SummaryFailed, clears no output that the model hasn't read, and goes on with the context it has. The next
// model call tries again, if its context is still past the limit. A cancel while a summary is written ends the
// answer.
//
// # The compaction hook
//
// Ahead of each compaction that has something to leave out, the answer calls each hook.Hooks.BeforeCompact of
// Agent.Hooks in list order, with the outputs to clear or the items to summarize, and then does what the last
// one leaves chosen. A compaction goes on, or is skipped for that model call, and a checkpoint may have the
// hooks' summary, which sends no request, and stores the session.Checkpoint alone, with no session.Usage.
//
// The checkpoint still has its turn after a clearing that was skipped, when the context is past its limit.
// Once a hook has skipped either, the answer clears no output that the model hasn't read ahead of that model
// call, as after a summary that failed, and goes on with the context it has. Otherwise that last clearing has
// its own call of the hooks, which says that it is the last resort.
//
// A hook's error ends the answer as a failure, wrapped with the hook's place in Agent.Hooks, the layer, and the
// model call's place, and a panic is handled as a tool's is. Nothing of the compaction is then stored, and
// what was stored before it stays, such as the clearing before a checkpoint. Like a model-call hook, it must
// not append to in.Session.
//
// # The model-call hooks
//
// Ahead of each model call, the answer calls each hook.Hooks.BeforeModel of Agent.Hooks in list
// order, with the call's place from 1 and a copy of the request it will send, which the hook may
// change. The ended tasks' items and in.Input are stored by then, and each hook's items are as it
// returns, so a hook that reads in.Session finds all that came before it there, the images and clips
// the request moves or withholds among them, without their bytes, which session.Session.Part reads. A
// hook must not append to in.Session, or the answer's next append conflicts. Each of these appends
// must answer its own calls: one that would hold a call with no output fails the answer, naming the
// call, and stores nothing. The hooks run again whenever a call's input is gathered again: more than
// once for the first call, as "An unfinished session" describes, and after each wake that brings no
// input.
//
// What each hook.Usage a hook returns holds is stored after the hook's items and pins and counted in
// AnswerEnd's Usage, under its model's name. The model isn't sent it, and it never counts as a reply.
//
// A change a hook makes to the request is sent, with the items, for that model call and its repeats
// alone, and nothing of it is stored; with an Agent.FinalTool, the call then requires a tool call
// whatever tool choice the hooks left. No hook sees or changes a reply.
//
// A hook's error ends the answer as a failure, wrapped with the hook's place in Agent.Hooks and the model
// call's. A hook's panic is handled as a tool's is, as "The loop body" describes. After either, or a cancel
// while the hook runs, nothing of the hook's hook.Added is stored, and what was stored before it stays.
//
// # The tool-call hooks
//
// Each function call a reply makes, and each that never started in an unfinished session, is first
// given to each hook.Hooks.BeforeTool of Agent.Hooks in list order, before its tool is looked up.
// The arguments the last hook leaves are those the tool's Normalize, the policy, the call's
// session.ToolStart or the session.Stop that asks it, and its run take; the stored reply, its Turn's
// Output, and its ToolCall keep the model's own. A call that runs or is checked with the arguments
// its session stored, as an approved call, a rerun, or a collected one does, is given to no
// BeforeTool, and neither is a call denied or found interrupted with no check.
//
// Each output the answer stores for a call, as "Calls" describes, is first given to each
// hook.Hooks.AfterTool in list order: what the last leaves is stored, sent, and held by the
// ToolResult, the Turn's ToolOutputs, and a Result's Final, with the call's CallID. A call of
// Agent.FinalTool succeeds as its run does, whatever the hooks leave. No AfterTool is given the
// outputs an answer that fails or is cancelled closes its calls with.
//
// No hook runs between the policy's check and the tool's run, and none returns an effect: a
// rewrite the policy denies is denied, one it asks about is asked, and an output a hook replaces
// doesn't run a denied or asked call. A host that tightens an effect wraps Agent.Policy instead.
// The answer calls its hooks one at a time, on the goroutine that runs it.
//
// A tool-call hook's error ends the answer as a failure, wrapped with the hook's place in
// Agent.Hooks, BeforeTool or AfterTool, and the tool's name. Its call's output isn't stored, so the
// answer closes the call as "Calls" describes: one whose tool ran, or was collected, as failed and
// maybe run, and one that never started as not run. The turn's calls carried out before it keep
// their outputs, those after it are closed as not run, and those that wait go on waiting. A
// tool-call hook's panic is handled as a tool's is.
//
// # Tools
//
// The sources are read once, when the answer starts. A response's reasoning stays in the next model
// call's input, unchanged, with the tool calls it led to; the Client's format decides the form it
// is sent in. A tool call that names no tool, whose arguments aren't a JSON object, or that the
// policy denies is sent an error output, {"error": "..."}, as is a call whose tool or Normalize
// returns an error, a tool's tool.ErrSuspend aside, or whose result holds a part or an artifact
// tool.Result doesn't take, and the answer goes on. Invalid UTF-8 in an error output's text is sent as
// U+FFFD.
//
// Every request sends a function call's output whose parts are all text or images, a tool's or one
// the session or the host's items hold, as one string: the parts' texts that aren't empty,
// unchanged, and a note in place of each image, as "Media" describes, with a newline between each
// two, and an empty string when there are none. The events, the turns, and the session keep the
// parts.
//
// Every request likewise sends a function call whose arguments aren't a JSON object, the model's own
// or one the session or the host's items hold, with them as the one member of an object,
// {"invalid_arguments": ...}: the JSON value, or, for arguments that aren't JSON, their text as a
// string. The same arguments are always sent as the same bytes. An object is sent as it is, and empty
// arguments as {}. Only the request changes: the turns and the session keep the arguments as
// Turn.Output holds them, a model's arguments that aren't JSON as a JSON string, and the check that
// refuses the call is made on those.
//
// # Media
//
// A tool's result may hold images, protocol.InputImage parts, as tool.Result describes, and the
// session, in.Input, and the hooks' items may hold them in messages and in function call outputs, and
// audio clips, protocol.InputAudio parts, in messages. The events, the turns, and the session keep
// every image and clip as it is, though the entries of an Appended hold them without their bytes, as
// session.Item's Blobs says. Only each request changes, as the model call and its repeats send it. A
// request loads the bytes it sends from the session, and no others. The answer holds them for that model
// call and its repeats alone, and fails when they can't be loaded, unless they are missing.
//
// When Agent.Images is true, no function call output sends an image. In the output's string, each
// image is "[image 1: sent in a user message after the tool outputs]", counted from 1 in the output.
// After the last of the outputs that follow one another, those of one turn, the request holds a
// user message with their images, in order, each after a text that names it, its tool, and its call,
// "Image 1 from tool draw, call c1:". A message's images are sent as they are.
//
// When Agent.Images is false, the request holds no image at all: each, in a message or an output, is
// a text such as "[image 2 not sent: this model cannot receive images]" in its place, and no user
// message is added. The number is the image's on the session's current branch, as session.Media
// counts it.
//
// When Agent.Audio is true, a message's clips are sent as they are. When it is false, each is a text
// such as "[clip 1 not sent: this model cannot receive audio]", numbered the same way. A tool's
// result can't hold a clip. An output of the session's or the host's items that does is sent as it
// is, its images included, whatever the model takes.
//
// Before the first ModelEvent of a model call that withholds or misses images or clips, once its input is
// stored, the answer yields a MediaWithheld that names each entry that holds them. The session keeps
// those it withholds, so an Agent whose model takes them sends them on a later answer.
//
// An image or clip that the request would send, but whose bytes are missing from the session's store, is
// a text such as "[image 2 not sent: its file is missing]" or "[clip 1 not sent: its file is missing]" in
// its place, numbered the same way, and the answer goes on. The other images of an output that misses one
// take that number too, in the output's string and in the user message.
//
// This happens to the request before each hook.Hooks.BeforeModel sees it, and to the items each
// returns once it has: a hook sees the request as it will be sent. What a hook puts in the request
// itself is sent as it leaves it.
//
// # Artifacts
//
// A tool's result may also hold artifacts, files that the session keeps as named versions, as
// session.Artifacts numbers them. Each is stored in one append with the call's output, whether the call ran,
// was approved, was run again, or was collected, and also when the answer was cancelled as it ran. A call
// that suspends, or whose Run or Collect returns an error, stores none.
//
// The output that the model reads ends with a line for each, in the result's order, such as "[artifact
// summary saved as version 2, text/markdown, 12 KB]". The size is in bytes below 1,000 of them, in whole KB
// of 1,000 bytes below 1,000,000, and in whole MB of 1,000,000 bytes from there, rounded down. An AfterTool
// hook gets the output with these lines, and changes what the model reads of them, not what is stored. No
// request holds an artifact's bytes, and neither does an event, a turn, or the answer once they are stored.
//
// Each Run and Collect finds in its tool.Call's Artifacts the versions on the session's current branch as it
// is called, those of the turn's earlier calls included. Bytes that are missing from the session's store fail
// only the opening of that version.
//
// # The final tool
//
// With an Agent.FinalTool, the answer ends once a call of that tool succeeds: its Run returns no
// error and its result can be sent. The turn's other calls still run, and the turn is yielded; then
// the answer ends with no further model call, the call and its output in its Result's Final. A call
// of the final tool that fails, is refused, or is denied goes back to the model as any other does.
//
// When another call of the turn asks or is suspended, the answer stops instead, and its Result has
// no Final. Once Resume has decided those calls, it calls the model again, unless one of them is
// itself a call of the final tool that succeeds, so the model may call the final tool a second time.
//
// A completed response with no tool call fails the answer once its turn is yielded, even while tasks
// run.
//
// # Background tasks
//
// A tool's Run and Collect, and a hook, can start background tasks with task.Start, from the ctx they are
// given; a loop body has no such ctx. Each task's end is yielded as a TaskEnd, and its items are stored
// ahead of the next model call, in its Turn.Input.
//
// When the model answers with no tool calls while tasks run and none of their items is ready, the
// answer yields Waiting, then waits for a task to end with items or for a wake on in.Wake, and calls
// the model again. If every task ends with no items first, the answer ends with the last response.
//
// When the answer stops at an asked or suspended call, or ends at its final tool, it lets its
// running tasks end, which no wake cuts short, and returns the items not yet delivered in its
// Result's Ended. An answer that fails or is cancelled cancels its tasks, and yields no TaskEnd for
// a task that ends from then on. Items not yet stored by then are in the TaskEnds alone.
//
// # Cleanups
//
// A tool's Run and Collect, and a hook, can also register a function with task.Cleanup, from the ctx they
// are given, for what must not outlive the answer but that the answer doesn't wait on, such as a server a
// call started. The answer runs them all, at the same time as each other, and waits for each to return.
// It does so however it ends: finished, stopped, failed, cancelled, panicked, or left by the host.
//
// They run once the answer's tasks have ended, and before its End is stored, its scratch is closed, and
// its AnswerEnd is yielded. So a session whose End is stored has nothing left running that a
// cleanup stops. When the End shares the last turn's last append, they run just before that append, and
// what it holds isn't stored until they return. An answer that stores no End runs them all the same. When
// an answer goes on after its End, as "The session" describes, the cleanups registered by then have run.
//
// # The loop body
//
// Events come one at a time, on the goroutine that ranges over the sequence. The answer runs on
// another, where it calls the session's store, the sources, the hooks, the policy, and the tools, and it
// goes on only once the loop body has handled the event: the next model call waits for TurnEnd's
// body. The answer doesn't wait for the body of a TaskEnd, which may run at the same time as the hooks,
// the policy, and the tools, so what they share with that body needs its own synchronization. A loop
// body that blocks waiting for a later event deadlocks, whichever event it handles.
//
// Leaving the loop, by a break, a return, a panic, or runtime.Goexit, cancels the answer. Once ctx is done
// no event follows but AnswerEnd, and the sequence ends with an error matching ctx's, unless the AnswerEnd
// of an answer that succeeded was already yielded. However the loop ends, control leaves it only once the
// answer's goroutine and every background task and cleanup have ended, and its End is stored or has failed
// to be, so a source, hook, policy, tool, or task that doesn't return when its ctx is done holds the loop,
// as does a cleanup that doesn't return, or a store that doesn't return from an append.
//
// A panic in a source, the store, a hook, the policy, a tool, or a cleanup ends the answer and is raised
// again on the ranging goroutine with its original value, once the End is stored or has failed to be. The
// first panic is the one raised, even when a cleanup or storing the End panics too. The stack it is raised
// with is the ranging goroutine's: the stack where it began is lost, and a tool that needs it recovers the
// panic itself. One that calls runtime.Goexit ends the answer with an error, except a cleanup, which has
// then returned. A panic in a background task's work is not recovered: it ends the program.
//
// Run panics when a required field is missing, a source is nil, or Agent.Compaction can't work. A tool with
// no Run panics once its source is read, as the sequence is ranged.
func (a Agent) Run(ctx context.Context, in Answer) iter.Seq2[Event, error] {
	a.require("Run", in)
	return a.answer(ctx, in, MethodRun, func(ctx context.Context, c *cycle) (Result, error) {
		return c.run(ctx)
	})
}

func (a Agent) answer(ctx context.Context, in Answer, method Method, cycling func(context.Context, *cycle) (Result, error)) iter.Seq2[Event, error] {
	a.Trusted, a.Untrusted, a.Hooks = slices.Clone(a.Trusted), slices.Clone(a.Untrusted), slices.Clone(a.Hooks)
	if a.ParallelToolCalls != nil {
		a.ParallelToolCalls = new(*a.ParallelToolCalls)
	}
	in.Input, in.Pins = copyItems(in.Input), slices.Clone(in.Pins)
	var ranged atomic.Bool
	return func(yield func(Event, error) bool) {
		if ranged.Swap(true) {
			yield(nil, errors.New("agent: the answer's sequence is single-use and was already ranged over"))
			return
		}
		answerCtx, cancel := context.WithCancel(ctx)
		c := &cycle{agent: a, in: in, method: method, stream: newStream(cancel)}
		go c.stream.run(
			func() (Result, error) { return c.answer(answerCtx, cycling) },
			c.end,
			func() error { return c.breakOff(answerCtx) },
		)
		c.stream.deliver(ctx, yield)
	}
}

func (a Agent) require(method string, in Answer) {
	switch {
	case a.Client == nil:
		panic(fmt.Sprintf("agent: Agent.%s requires a Client", method))
	case a.Model == "":
		panic(fmt.Sprintf("agent: Agent.%s requires a Model", method))
	case a.MaxCalls <= 0:
		panic(fmt.Sprintf("agent: Agent.%s requires a positive MaxCalls", method))
	case in.Session == nil:
		panic(fmt.Sprintf("agent: Agent.%s requires a Session", method))
	}
	if err := a.Compaction.Validate(); err != nil {
		panic(fmt.Sprintf("agent: Agent.%s requires a Compaction that can work: %v", method, err))
	}
	for i, source := range a.Trusted {
		if source == nil {
			panic(fmt.Sprintf("agent: Agent.%s requires a source at Trusted[%d]", method, i))
		}
	}
	for i, source := range a.Untrusted {
		if source == nil {
			panic(fmt.Sprintf("agent: Agent.%s requires a source at Untrusted[%d]", method, i))
		}
	}
}

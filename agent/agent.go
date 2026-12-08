package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"slices"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

// ErrMaxCalls is the error an answer ends with once it has made its most model calls and would go
// on: the last of them called tools, or background tasks still run or have items to deliver. It is
// wrapped, matched with errors.Is.
var ErrMaxCalls = errors.New("agent: the answer reached its most model calls")

// ErrPending is the error Agent.Run's or Agent.Await's answer ends with, wrapped, when the session's
// items hold a function call with no output: the model can't be called until Agent.Resume decides
// the call.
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
	// Trusted are the sources whose tools' declarations the host vouches for: the policy sees them
	// as a call's Facts.
	Trusted []tool.Source
	// Untrusted are the sources whose tools' declarations are claims alone: the policy sees them as
	// a call's Hints.
	Untrusted []tool.Source
	// FinalTool names the tool whose successful call ends the answer, as Run describes. It is the
	// Name of a tool one of the sources offers. With it, every model call requires the model to call
	// a tool, any of those offered; empty leaves that to the model.
	FinalTool string
	// Policy decides each tool call's effect; nil is policy.Default.
	Policy policy.Policy
	// MaxCalls is the most model calls one answer makes, the calls after a wait counted and the
	// repeats MaxRepeats allows not. It is required to be positive.
	MaxCalls int
	// MaxRepeats is the most times each model call is repeated, as Run describes, whatever the causes:
	// at 2, one call sends up to 3 requests, the Client's own retries aside. Zero repeats none.
	MaxRepeats int
	// MaxTasks is the most background tasks one answer runs at once, the limit task.Start holds it
	// to. Zero sets no limit.
	MaxTasks int
}

// Answer is one answer's inputs.
type Answer struct {
	// Items are the session's items, oldest first. They are copied.
	Items []protocol.Item
	// Wake wakes the answer while it waits on its background tasks: once it receives, the answer
	// calls Before and the model. The answer takes a waiting wake ahead of each call to Before, so a
	// wake sent while it doesn't wait is spent on the next Before; a channel of capacity one, sent to
	// without blocking, holds one wake. A wake doesn't keep an answer with no running task from
	// ending. Nil wakes the answer only at a task's end.
	Wake <-chan struct{}
	// Before is called ahead of each model call, with the call's place from 1, and returns items to
	// add to the call's Turn.Input, such as messages queued while the answer ran. An error it returns
	// ends the answer. Nil adds none.
	Before func(ctx context.Context, call int) ([]protocol.Item, error)
	// Scratch is the session's scratch directory, which each tool.Call carries; the host opens and
	// closes it. Nil gives the calls none.
	Scratch *os.Root
}

// Run answers a session, whose items are in.Items, as a sequence of events. It calls the model,
// checks each tool call the model makes against the policy, runs the allowed ones, and calls the
// model again with their outputs, until the model answers with no tool calls and no background task
// is left to wait on, a call of Agent.FinalTool succeeds, a call asks for a person's decision, or a
// tool suspends its call with tool.ErrSuspend. When calls ask or are suspended, the turn's other
// calls still run, and the answer stops once its turn is yielded, the asked calls in its Result's
// Pending and the suspended ones in its Suspended. Resume takes them up.
//
// # Events and errors
//
// Each pair holds an event or an error, never both. The last event of an answer that doesn't fail
// is AnswerEnd, with its Result; an answer that fails ends with one error in place of it. The
// sequence is lazy: nothing runs until it is ranged, and ranging over it again runs the answer
// again, from the inputs Run was given, with its sources, model calls, and tools.
//
// The answer can end with ErrPending, before a source is read, and with ErrMaxCalls,
// ErrMaxOutputTokens, and ErrForcingRefused. It ends with an error when a source can't be read, a
// tool's name is offered twice, or no source offers Agent.FinalTool, all before the first model call
// or tool run, and when Before or the policy fails, a model call fails and isn't repeated, or its
// response is failed or incomplete. A model call that doesn't complete has no TurnEnd.
//
// # Repeats
//
// A model call whose stream started and then broke is sent again, up to Agent.MaxRepeats times: its
// connection dropped, it ended before its terminal event, or it was silent for the Client's
// ai.Options.StreamIdleTimeout. A Repeat is yielded ahead of each repeat, and the same request is
// sent: Before isn't called again, and nothing of the broken reply enters the turn. Background tasks
// run on, and the items of one that ends meanwhile wait for the next model call. Once no repeat is
// left, the answer ends with the last failure's error, wrapped.
//
// A parse error is repeated the same way, under the same limit: llama.cpp reports that the model's
// output doesn't match the format it expected, in a 500 or in a stream that had started. The request
// then ends with one added user message, which says the last reply couldn't be parsed and asks for
// another; nothing else in it changes, the tool choice included. Later repeats of the same model call
// keep the message, whatever their cause. No Turn and no other model call's input holds it.
//
// No other failure is repeated. One before the stream starts is left to the Client's
// ai.Options.Retry, which applies to a repeat's request as to any other. The caller's own deadline or
// cancellation ends the answer, as does the http.Client's Timeout, which bounds a whole reply however
// steadily it streams: that error names the timeout and points to StreamIdleTimeout, which bounds
// only silence.
//
// # Tools
//
// The sources are read once, when the answer starts. A response's reasoning stays in the next model
// call's input, unchanged, with the tool calls it led to; the Client's format decides the form it
// is sent in. A tool call that names no tool, whose arguments aren't a JSON object, or that the
// policy denies is sent an error output, {"error": "..."}, as is a call whose tool or Normalize
// returns an error, a tool's tool.ErrSuspend aside, or whose result holds a part tool.Result
// doesn't take, and the answer goes on. Invalid UTF-8 in an error output's text is sent as U+FFFD.
//
// Every request sends a function call's output whose parts are all text, a tool's or one the host's
// items hold, as one string: the parts' texts that aren't empty, unchanged, with a newline between
// each two, and an empty string when there are none. The events, the turns, and the host's items
// keep the parts.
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
// A tool's Run and Before can start background tasks with task.Start, from the ctx they are given; a
// loop body has no such ctx. Each task's end is yielded as a TaskEnd, and its items are added to the
// next model call's Turn.Input.
//
// When the model answers with no tool calls while tasks run and none of their items is ready, the
// answer yields Waiting, then waits for a task to end with items or for a wake on in.Wake, and calls
// the model again. If every task ends with no items first, the answer ends with the last response.
//
// When the answer stops at an asked or suspended call, or ends at its final tool, it lets its
// running tasks end, which no wake cuts short, and returns the items not yet delivered in its
// Result's Ended. An answer that fails or is cancelled cancels its tasks, and yields no TaskEnd for
// a task that ends from then on.
//
// # The loop body
//
// Events come one at a time, on the goroutine that ranges over the sequence. The answer runs on
// another, where it calls the sources, Before, the policy, and the tools, and it goes on only once
// the loop body has handled the event: a turn saved in TurnEnd's body is saved before the next model
// call. The answer doesn't wait for the body of a TaskEnd, which may run at the same time as Before,
// the policy, and the tools, so what they share with that body needs its own synchronization. A loop
// body that blocks waiting for a later event deadlocks, whichever event it handles.
//
// Leaving the loop, by a break, a return, a panic, or runtime.Goexit, cancels the answer. Once ctx is
// done no event follows, and the sequence ends with an error matching ctx's, unless AnswerEnd was
// already yielded. However the loop ends, control leaves it only once the answer's goroutine and
// every background task have ended, so a source, Before, policy, tool, or task that doesn't return
// when its ctx is done holds the loop.
//
// A panic in a source, Before, the policy, or a tool ends the answer and is raised again on the
// ranging goroutine with its original value. The stack it is raised with is the ranging goroutine's:
// the stack where it began is lost, and a tool that needs it recovers the panic itself. One that
// calls runtime.Goexit ends the answer with an error. A panic in a background task's work is not
// recovered: it ends the program.
//
// Run panics when a required field is missing or a source is nil. A tool with no Run panics once its
// source is read, as the sequence is ranged.
func (a Agent) Run(ctx context.Context, in Answer) iter.Seq2[Event, error] {
	a.require("Run")
	return a.answer(ctx, in, func(ctx context.Context, c *cycle) (Result, error) {
		return c.run(ctx)
	})
}

func (a Agent) answer(ctx context.Context, in Answer, cycling func(context.Context, *cycle) (Result, error)) iter.Seq2[Event, error] {
	a.Trusted, a.Untrusted = slices.Clone(a.Trusted), slices.Clone(a.Untrusted)
	if a.ParallelToolCalls != nil {
		a.ParallelToolCalls = new(*a.ParallelToolCalls)
	}
	in.Items = copyItems(in.Items)
	return func(yield func(Event, error) bool) {
		cycleCtx, cancel := context.WithCancel(ctx)
		s := newStream(cancel)
		go s.run(func() (Result, error) {
			ctx, tasks := task.NewGroup(cycleCtx, task.Options{Limit: a.MaxTasks, OnEnd: s.taskEnds.add})
			defer tasks.Stop()
			defer s.taskEnds.close()
			return cycling(ctx, &cycle{agent: a, in: in, tasks: tasks, stream: s})
		})
		s.deliver(ctx, yield)
	}
}

func (a Agent) require(method string) {
	switch {
	case a.Client == nil:
		panic(fmt.Sprintf("agent: Agent.%s requires a Client", method))
	case a.Model == "":
		panic(fmt.Sprintf("agent: Agent.%s requires a Model", method))
	case a.MaxCalls <= 0:
		panic(fmt.Sprintf("agent: Agent.%s requires a positive MaxCalls", method))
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

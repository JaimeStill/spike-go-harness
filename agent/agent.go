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
	"github.com/JaimeStill/spike-go-harness/tool"
)

// ErrMaxCalls is the error an answer ends with once it has made its most model calls and the last
// of them still called tools; it is wrapped, matched with errors.Is.
var ErrMaxCalls = errors.New("agent: the answer reached its most model calls")

// ErrPending is the error Agent.Run's answer ends with, wrapped, when the session's items hold a
// function call with no output: the model can't be called until Agent.Resume decides the call.
var ErrPending = errors.New("agent: the session holds calls awaiting a decision")

// Agent is what one answer after another shares. Client, Model, and a positive MaxCalls are
// required; every other field's zero value leaves its part out.
type Agent struct {
	// Client sends the model calls. It is required.
	Client *ai.Client
	// Model names the model to call. It is required.
	Model string
	// Instructions is the system prompt, sent with every model call.
	Instructions string
	// Trusted are the sources whose tools' declarations the host vouches for: the policy sees them
	// as a call's Facts.
	Trusted []tool.Source
	// Untrusted are the sources whose tools' declarations are claims alone: the policy sees them as
	// a call's Hints.
	Untrusted []tool.Source
	// Policy decides each tool call's effect; nil is policy.Default.
	Policy policy.Policy
	// MaxCalls is the most model calls one answer makes. It is required to be positive.
	MaxCalls int
}

// Answer is one answer's inputs.
type Answer struct {
	// Items are the session's items, oldest first. They are copied.
	Items []protocol.Item
	// Before is called ahead of each model call, with the call's place from 1, and returns the
	// items to add to the input after everything before it, such as messages queued while the
	// answer ran. An error it returns ends the answer. Nil adds none.
	Before func(ctx context.Context, call int) ([]protocol.Item, error)
	// Scratch is the session's scratch directory, which each tool.Call carries; the host opens and
	// closes it. Nil gives the calls none, and the policy then sees no tool as confined to scratch.
	Scratch *os.Root
}

// Run answers a session, whose items are in.Items, as a sequence of events. It calls the model,
// checks each tool call the model makes against the policy, runs the allowed ones, and calls the
// model again with their outputs, until the model answers with no tool calls, a call asks for a
// person's decision, or a tool suspends its call with tool.ErrSuspend. When calls ask or are
// suspended, the turn's other calls still run, and the answer ends once its turn is yielded, the
// asked calls in its Result's Pending and the suspended ones in its Suspended. Resume takes them up.
//
// # Events and errors
//
// Each pair holds an event or an error, never both. The last event of an answer that doesn't fail
// is AnswerEnd, with its Result; an answer that fails ends with one error in place of it. The
// sequence is lazy: nothing runs until it is ranged, and ranging over it again runs the answer
// again, from the inputs Run was given, with its sources, model calls, and tools.
//
// The answer ends with an error matching ErrPending when in.Items hold a function call with no
// output, and ErrMaxCalls when the model still calls tools after MaxCalls calls. It ends with an
// error when a source can't be read or a tool's name is offered twice, both before the first model
// call, and when Before or the policy fails, a model call fails, its stream breaks, or its response
// is failed or incomplete. A model call that doesn't complete has no TurnEnd.
//
// # Tools
//
// The sources are read once, when the answer starts. A tool call that names no tool, whose arguments
// aren't a JSON object, or that the policy denies is sent an error output, {"error": "..."}, as is a
// call whose tool or Normalize returns an error, a tool's tool.ErrSuspend aside, or whose result
// holds a part a tool output can't carry, and the answer goes on.
//
// # The loop body
//
// Events come one at a time, on the goroutine that ranges over the sequence. The answer runs on
// another, where it calls the sources, Before, the policy, and the tools, and it goes on only once
// the loop body has handled the event: a turn saved in TurnEnd's body is saved before the next model
// call. A loop body that blocks waiting for a later event therefore deadlocks. A body that handles a
// background task's end may run at the same time as Before, the policy, and the tools, so what they
// share with the body needs its own synchronization.
//
// Leaving the loop, by a break, a return, a panic, or runtime.Goexit, cancels the answer. Once ctx is
// done no event follows, and the sequence ends with an error matching ctx's, unless AnswerEnd was
// already yielded. However the loop ends, control leaves it only once the answer's goroutine has
// ended, so a source, Before, policy, or tool that doesn't return when its ctx is done holds the
// loop.
//
// A panic in a source, Before, the policy, or a tool ends the answer and is raised again on the
// ranging goroutine with its original value. The stack it is raised with is the ranging goroutine's:
// the stack where it began is lost, and a tool that needs it recovers the panic itself. One that
// calls runtime.Goexit ends the answer with an error.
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
	in.Items = copyItems(in.Items)
	return func(yield func(Event, error) bool) {
		cycleCtx, cancel := context.WithCancel(ctx)
		s := newStream(cancel)
		go s.run(func() (Result, error) {
			return cycling(cycleCtx, &cycle{agent: a, in: in, stream: s})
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

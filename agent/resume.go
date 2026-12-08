package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/standards-lab/go-ai/protocol"
)

// ErrNothingPending is the error Agent.Resume's answer ends with when no call waits on the session's
// current branch; it is matched with errors.Is.
var ErrNothingPending = errors.New("agent: the session holds no call awaiting a decision")

// ErrDecisions is the error Agent.Resume's answer ends with, wrapped, when its decisions don't
// decide every pending call exactly once.
var ErrDecisions = errors.New("agent: the decisions don't decide every pending call exactly once")

// Decision is a person's decision on a pending call: approve it, or deny it with an optional note
// the model reads.
type Decision struct {
	// CallID is the pending call's id.
	CallID string
	// Approve runs the call, unless the policy now denies it; false denies it.
	Approve bool
	// Note is sent to the model with a denial; empty sends none.
	Note string
}

// Resume continues in.Session, whose answer stopped, with one decision per pending call: a call that
// waits on its current branch, as session.Session.Waiting returns them, whether it was asked or
// suspended. Pending calls that share an id take its decisions in order. The session may have been
// opened since the stop, in another process too.
//
// Resume checks each approved call against the policy again and runs it unless the policy now
// denies it; an ask counts as approved. It sends a call the person denied {"error": "the person
// denied the call", "note": "..."}, the note absent when empty. It yields no ToolCall for these
// calls, only a ToolResult for each output, in the pending calls' order, and then the TurnEnd of a
// Turn whose Call is 0. That turn is stored in one append, as Run's are: its outputs, then a
// session.Stop if a call is suspended again, with no session.Response, and ahead of in.Input. It is
// the answer's first append, so it starts with the session.Begin, and it ends with the session.End
// when the answer ends there, as Run describes.
//
// When an approved call's tool suspends it again, the other calls are still decided, and the answer
// stops as Run's does at a suspended call, with no model call. Otherwise, when an approved call of
// Agent.FinalTool succeeds, the answer ends with it, as Run's does, with no model call. Otherwise
// it goes on as Run's does, its model calls numbered from 1 and in.Input ahead of the first.
//
// Before the first decision is carried out, Resume checks in.Session against the store, so one that
// is out of date, whose calls another process may have settled, ends the answer with an error
// matching store.ErrConflict before any tool runs. The check holds nothing: two answers that resume
// the same calls at the same time can both pass it and both run the approved ones, and only one
// then stores their outputs. A host that could do that prevents it with a lock of its own around
// Resume.
//
// The answer can end with ErrNothingPending and ErrDecisions, both before a source is read.
// Everything else Run documents, ErrPending aside, holds for Resume.
func (a Agent) Resume(ctx context.Context, in Answer, decisions []Decision) iter.Seq2[Event, error] {
	a.require("Resume", in)
	decisions = slices.Clone(decisions)
	return a.answer(ctx, in, func(ctx context.Context, c *cycle) (Result, error) {
		return c.resume(ctx, decisions)
	})
}

func (c *cycle) resume(ctx context.Context, decisions []Decision) (Result, error) {
	calls, stranded := c.unanswered()
	if len(stranded) > 0 {
		return Result{}, strandedError(stranded)
	}
	if len(calls) == 0 {
		return Result{}, ErrNothingPending
	}
	decided, err := decide(calls, decisions)
	if err != nil {
		return Result{}, err
	}
	if c.tools, err = c.agent.tools(ctx); err != nil {
		return Result{}, err
	}
	if err := c.store(ctx); err != nil {
		return Result{}, fmt.Errorf("agent: check the session before resuming it: %w", err)
	}
	var turn Turn
	for i, fc := range calls {
		if err := c.settle(ctx, &turn, fc, decided[i]); err != nil {
			return Result{}, fmt.Errorf("agent: resume tool %s: %w", fc.Name, err)
		}
	}
	if err := c.storeTurn(ctx, turn); err != nil {
		return Result{}, fmt.Errorf("agent: store resume's turn: %w", err)
	}
	if err := c.stream.emit(ctx, TurnEnd{Turn: turn}); err != nil {
		return Result{}, fmt.Errorf("agent: resume's turn: %w", err)
	}
	if turn.stopped() {
		return c.stop(ctx, Result{Suspended: turn.Suspended})
	}
	if c.final != nil {
		return c.stop(ctx, Result{Final: c.final})
	}
	return c.loop(ctx)
}

func (c *cycle) settle(ctx context.Context, turn *Turn, fc protocol.FunctionCall, d Decision) error {
	if !d.Approve {
		return c.answered(ctx, turn, fc, protocol.FunctionCallOutput{
			CallID: fc.CallID, Output: errorOutput("the person denied the call", d.Note),
		})
	}
	k, err := c.check(ctx, fc)
	if err != nil {
		return err
	}
	return c.execute(ctx, turn, fc, k)
}

func decide(calls []protocol.FunctionCall, decisions []Decision) ([]Decision, error) {
	open := make(map[string][]int, len(calls))
	for i, fc := range calls {
		open[fc.CallID] = append(open[fc.CallID], i)
	}
	decided := make([]Decision, len(calls))
	for _, d := range decisions {
		waiting, ok := open[d.CallID]
		if !ok {
			return nil, fmt.Errorf("%w: call %q is not pending", ErrDecisions, d.CallID)
		}
		if len(waiting) == 0 {
			return nil, fmt.Errorf("%w: call %q is decided twice", ErrDecisions, d.CallID)
		}
		decided[waiting[0]] = d
		open[d.CallID] = waiting[1:]
	}
	for _, fc := range calls {
		if len(open[fc.CallID]) > 0 {
			return nil, fmt.Errorf("%w: call %q is undecided", ErrDecisions, fc.CallID)
		}
	}
	return decided, nil
}

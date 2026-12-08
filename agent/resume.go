package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/standards-lab/go-ai/protocol"
)

// ErrNothingPending is the error Agent.Resume's answer ends with when the session's items hold no
// function call without an output; it is matched with errors.Is.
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

// Resume continues a session whose answer stopped, and whose items, the stopped turn's included,
// are in.Items, with one decision per pending call: a function call in in.Items with no output,
// whether it was asked or suspended. Pending calls that share an id take its decisions in order.
//
// Resume checks each approved call against the policy again and runs it unless the policy now
// denies it; an ask counts as approved. It sends a call the person denied {"error": "the person
// denied the call", "note": "..."}, the note absent when empty. It yields no ToolCall for these
// calls, only a ToolResult for each output, in the pending calls' order, and then the TurnEnd of a
// Turn whose Call is 0. When an approved call's tool suspends it again, the other calls are still
// decided, and the answer stops as Run's does at a suspended call, with no model call. Otherwise,
// when an approved call of Agent.FinalTool succeeds, the answer ends with it, as Run's does, with no
// model call. Otherwise it goes on as Run's does, its model calls numbered from 1.
//
// The answer can end with ErrNothingPending and ErrDecisions, both before a source is read.
// Everything else Run documents, ErrPending aside, holds for Resume.
func (a Agent) Resume(ctx context.Context, in Answer, decisions []Decision) iter.Seq2[Event, error] {
	a.require("Resume")
	decisions = slices.Clone(decisions)
	return a.answer(ctx, in, func(ctx context.Context, c *cycle) (Result, error) {
		return c.resume(ctx, decisions)
	})
}

func (c *cycle) resume(ctx context.Context, decisions []Decision) (Result, error) {
	calls := Unanswered(c.in.Items)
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
	var turn Turn
	for i, fc := range calls {
		if err := c.settle(ctx, &turn, fc, decided[i]); err != nil {
			return Result{}, fmt.Errorf("agent: resume tool %s: %w", fc.Name, err)
		}
	}
	if err := c.stream.emit(ctx, TurnEnd{Turn: turn}); err != nil {
		return Result{}, fmt.Errorf("agent: resume's turn: %w", err)
	}
	if len(turn.Suspended) > 0 {
		return c.stop(ctx, Result{Suspended: turn.Suspended})
	}
	if c.final != nil {
		return c.stop(ctx, Result{Final: c.final})
	}
	return c.loop(ctx, append(slices.Clone(c.in.Items), turn.Items()...))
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

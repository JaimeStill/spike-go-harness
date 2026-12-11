package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/JaimeStill/spike-go-harness/session"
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
	// Entry is the ID of the pending call's entry, as session.Pending's and session.Suspended's Entry
	// have it.
	Entry string
	// Approve runs the call, unless the policy now denies it; false denies it.
	Approve bool
	// Note is sent to the model with a denial; empty sends none.
	Note string
}

// Resume continues in.Session, whose answer stopped, with one decision per pending call, in any order:
// a call that waits on its current branch, as session.Session.Waiting returns them, whether it was asked
// or suspended. The session may have been opened since the stop, in another process too.
//
// Resume settles the pending calls as Run's "Calls" describes, in order and ahead of in.Input. It checks
// each approved call against the policy again and runs it unless the policy now denies it; an ask counts
// as approved. The call runs with the arguments the session stored for it, as session.OpenCall's
// Arguments has them, and its tool's Normalize runs again only when there are none. No
// hook.Hooks.BeforeTool is called for it again; each hook.Hooks.AfterTool is, on its output. Resume
// sends a call the person denied {"error": "the person denied the call", "note": "..."}, the note
// absent when empty.
//
// In an unfinished session, calls that don't wait may have no output either. They take no decision, and
// Resume settles them in the same pass, as Run does in "An unfinished session", so one of them may be
// asked.
//
// When a call is asked, or a tool suspends its call, again or for the first time, the other calls are
// still settled, and the answer stops as Run's does, with no model call. Otherwise, when a call of
// Agent.FinalTool succeeds, or had in an unfinished session, the answer ends with it, as Run's does, with
// no model call. Otherwise it goes on as Run's does, its model calls numbered from 1 and in.Input ahead of
// the first.
//
// An in.Session that is out of date, whose calls another process may have settled, ends the answer with
// an error matching store.ErrConflict before the policy is asked or any tool runs. Of two answers that
// resume the same calls at the same time, only one stores an approved call's session.ToolStart, and only
// that one runs the call: the other ends with an error matching store.ErrConflict. Both may check the
// policy and run Normalize.
//
// The answer can end with ErrNothingPending and ErrDecisions, both before a source is read.
// Everything else Run documents, ErrPending aside, holds for Resume.
func (a Agent) Resume(ctx context.Context, in Answer, decisions []Decision) iter.Seq2[Event, error] {
	a.require("Resume", in)
	decisions = slices.Clone(decisions)
	return a.answer(ctx, in, MethodResume, func(ctx context.Context, c *cycle) (Result, error) {
		return c.resume(ctx, decisions)
	})
}

func (c *cycle) resume(ctx context.Context, decisions []Decision) (Result, error) {
	open := c.in.Session.Unanswered()
	waiting, others := byWaiting(open)
	if err := c.refuseStranded(others); err != nil {
		return Result{}, err
	}
	if len(waiting) == 0 {
		return Result{}, ErrNothingPending
	}
	decided, err := decide(waiting, decisions)
	if err != nil {
		return Result{}, err
	}
	if err := c.announce(ctx); err != nil {
		return Result{}, err
	}
	if c.tools, err = c.agent.tools(ctx); err != nil {
		return Result{}, err
	}
	r, ended, err := c.settle(ctx, open, decided)
	if err != nil || ended {
		return r, err
	}
	return c.loop(ctx)
}

func decide(calls []session.OpenCall, decisions []Decision) (map[string]Decision, error) {
	pending := make(map[string]session.OpenCall, len(calls))
	for _, call := range calls {
		pending[call.Entry] = call
	}
	decided := make(map[string]Decision, len(calls))
	for _, d := range decisions {
		call, ok := pending[d.Entry]
		if !ok {
			return nil, fmt.Errorf("%w: entry %q is not a pending call's; those pending are %s", ErrDecisions, d.Entry, describe(calls))
		}
		if _, twice := decided[d.Entry]; twice {
			return nil, fmt.Errorf("%w: %s is decided twice", ErrDecisions, describe([]session.OpenCall{call}))
		}
		decided[d.Entry] = d
	}
	undecided := slices.DeleteFunc(slices.Clone(calls), func(call session.OpenCall) bool {
		_, ok := decided[call.Entry]
		return ok
	})
	if len(undecided) > 0 {
		return nil, fmt.Errorf("%w: undecided: %s", ErrDecisions, describe(undecided))
	}
	return decided, nil
}

func describe(calls []session.OpenCall) string {
	described := make([]string, len(calls))
	for i, call := range calls {
		described[i] = fmt.Sprintf("entry %q (call %q of tool %s)", call.Entry, call.Call.CallID, call.Call.Name)
	}
	return strings.Join(described, ", ")
}

package agent

import (
	"context"
	"fmt"
	"iter"
)

// Await continues in.Session when it waits on background work rather than on the model. It calls
// start with a ctx that task.Start takes, to start the answer's tasks, then waits for them as Run
// does when the model answers with no tool calls. Once a task ends with items or a wake comes, it
// goes on as Run does, its model calls numbered from 1 and in.Input ahead of the first. When its
// tasks end with no items and no wake comes, or start starts none, the answer ends with an empty
// Result and no model call, even when Agent.FinalTool is set, and stores nothing, in.Input
// included.
//
// In an unfinished session, Await first settles the calls with no output, as Run does, before it calls
// start. When that stops the answer or ends it with Result.Final, start isn't called. Otherwise, once it
// has settled calls, Await calls start and then the model at once, as Run goes on after a turn's tool
// outputs, with in.Input ahead of that call. It doesn't wait for a task first: the items of one that ends
// later reach a later model call, as they do in Run.
//
// With no call to settle, Await goes on as in any session, except that where Await would end with an
// empty Result and the answer that died had nothing left to do, it ends as Run's "An unfinished session"
// describes: with Final, with an empty Result, or with the failure of a reply that calls no tool. It
// then stores a session.Begin and a session.End, still without in.Input, and the session is no longer
// unfinished.
//
// The sources are read before start is called. The answer ends with start's error, wrapped, when it
// returns one, and cancels the tasks start had started. Await panics when start is nil. Everything
// else Run documents holds for Await, and what it says of a hook's ctx, panics, and runtime.Goexit
// holds for start.
func (a Agent) Await(ctx context.Context, in Answer, start func(ctx context.Context) error) iter.Seq2[Event, error] {
	a.require("Await", in)
	if start == nil {
		panic("agent: Agent.Await requires start")
	}
	return a.answer(ctx, in, MethodAwait, func(ctx context.Context, c *cycle) (Result, error) {
		return c.await(ctx, start)
	})
}

func (c *cycle) await(ctx context.Context, start func(context.Context) error) (Result, error) {
	settling := len(c.in.Session.Unanswered()) > 0
	r, ended, err := c.open(ctx)
	if err != nil || ended {
		return r, err
	}
	if err := start(ctx); err != nil {
		return Result{}, fmt.Errorf("agent: start the awaited tasks: %w", err)
	}
	if settling {
		return c.loop(ctx)
	}
	goOn, err := c.wait(ctx, 0)
	if err != nil {
		return Result{}, err
	}
	if !goOn {
		return c.leave(ctx)
	}
	return c.loop(ctx)
}

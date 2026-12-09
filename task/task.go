package task

import (
	"context"
	"errors"

	"github.com/standards-lab/go-ai/protocol"
)

// ErrLimit is the error Start returns, wrapped, when the answer already runs its limit of tasks.
var ErrLimit = errors.New("task: the answer runs its most tasks")

type groupKey struct{}

// Start starts work as a background task of the answer ctx belongs to, under id, and returns at
// once. Work runs on its own goroutine and returns the items to deliver to the model; a task that
// returns no items, or calls runtime.Goexit, ends without waking the answer. Work's ctx derives
// from the answer's, not from Start's ctx, and ends when the answer ends; work must return once it
// does. Work's ctx belongs to no answer, so a task can't start another from it.
//
// Start refuses a task beyond the answer's limit with ErrLimit, and returns an error when ctx
// belongs to no answer or its answer has stopped its tasks. It panics when work is nil.
func Start(ctx context.Context, id string, work func(ctx context.Context) []protocol.Item) error {
	if work == nil {
		panic("task: Start requires work")
	}
	g, _ := ctx.Value(groupKey{}).(*Group)
	if g == nil {
		return errors.New("task: Start's ctx belongs to no answer")
	}
	return g.start(id, work)
}

// Cleanup registers f to run as the answer ctx belongs to ends, however it ends, for what a call leaves
// behind that isn't work the answer waits on, such as a server it started. Unlike a task, it doesn't keep
// the answer from ending. The answer waits for f to return before it reports its end, so f must not wait
// on the answer. By then ctx may be done. The answer's cleanups run at the same time as each other, once
// its tasks have ended, and f must not call the Group.
//
// Cleanup returns an error, and never runs f, when ctx belongs to no answer, as a task's doesn't, or its
// answer has ended. It panics when f is nil.
func Cleanup(ctx context.Context, f func()) error {
	if f == nil {
		panic("task: Cleanup requires a function")
	}
	g, _ := ctx.Value(groupKey{}).(*Group)
	if g == nil {
		return errors.New("task: Cleanup's ctx belongs to no answer")
	}
	return g.cleanup(f)
}

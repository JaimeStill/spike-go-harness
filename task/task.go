package task

import (
	"context"
	"errors"

	"github.com/standards-lab/go-ai/protocol"
)

// ErrLimit is the error Start returns, wrapped, when the answer already runs its limit of tasks; a
// tool that returns it refuses its call with an error output.
var ErrLimit = errors.New("task: the answer runs its most tasks")

type groupKey struct{}

// Start starts work as a background task of the answer ctx belongs to, under id, and returns at
// once. Work runs on its own goroutine and returns the items to deliver to the model; a task that
// returns no items, or calls runtime.Goexit, ends without waking the answer. Work's ctx derives
// from the answer's, not from Start's ctx, and ends when the answer ends; work must return once it
// does. Work's ctx belongs to no answer, so a task can't start another from it.
//
// Start returns an error matching ErrLimit when the answer runs its limit of tasks, and an error
// when ctx belongs to no answer or its answer has stopped its tasks. It panics when work is nil.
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

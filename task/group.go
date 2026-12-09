package task

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/standards-lab/go-ai/protocol"
)

// Options are a Group's optional settings.
type Options struct {
	// Limit is the most tasks the group runs at once; zero sets no limit.
	Limit int
	// OnEnd is called as each task ends, with the id Start was given and the items the task
	// returned, including a task that ends because the group is cancelled. Calls come one at a
	// time, each on its task's goroutine. The call and the items becoming ready are one step: no
	// Take returns a task's items before OnEnd is called for it, and the next Take after the call
	// holds them. OnEnd must return at once and must not call the Group or Start.
	OnEnd func(id string, items []protocol.Item)
}

// Group is the background tasks of one answer, the items of the ended ones that are ready to deliver,
// and the answer's cleanups. NewGroup makes one.
type Group struct {
	ctx    context.Context
	cancel context.CancelFunc
	limit  int
	onEnd  func(string, []protocol.Item)
	signal chan struct{}
	wg     sync.WaitGroup

	mu      sync.Mutex
	idle    sync.Cond
	stopped bool
	running int
	items   []protocol.Item

	cleaning sync.Mutex
	cleanups []func()
}

// NewGroup returns a Group and the context that belongs to it, derived from ctx, from which Start
// starts the group's tasks and Cleanup registers its cleanups. Cancelling ctx cancels the tasks. The
// caller calls Stop once the answer ends. A ctx that already belongs to another answer, or to a task of
// one, serves as any other.
func NewGroup(ctx context.Context, o Options) (context.Context, *Group) {
	ctx, cancel := context.WithCancel(ctx)
	g := &Group{
		ctx:    context.WithValue(ctx, groupKey{}, (*Group)(nil)),
		cancel: cancel,
		limit:  o.Limit,
		onEnd:  o.OnEnd,
		signal: make(chan struct{}, 1),
	}
	g.idle.L = &g.mu
	return context.WithValue(ctx, groupKey{}, g), g
}

func (g *Group) start(id string, work func(context.Context) []protocol.Item) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return errors.New("task: the answer has stopped its tasks")
	}
	if g.limit > 0 && g.running >= g.limit {
		return fmt.Errorf("%w: %d running", ErrLimit, g.running)
	}
	g.running++
	g.wg.Go(func() {
		var items []protocol.Item
		defer func() { g.end(id, items) }()
		items = work(g.ctx)
	})
	return nil
}

func (g *Group) end(id string, items []protocol.Item) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.running--
	g.items = append(g.items, items...)
	if g.onEnd != nil {
		g.onEnd(id, items)
	}
	if g.running == 0 {
		g.idle.Broadcast()
	}
	select {
	case g.signal <- struct{}{}:
	default:
	}
}

// State returns how many tasks run, and whether items of ended tasks are ready to take.
func (g *Group) State() (running int, ready bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.running, len(g.items) > 0
}

// Take returns the items of the tasks that ended since the last Take, in the order the tasks ended,
// and leaves none ready.
func (g *Group) Take() []protocol.Item {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.take()
}

func (g *Group) take() []protocol.Item {
	items := g.items
	g.items = nil
	return items
}

// Wait reports whether the answer has a reason to go on. It returns true at once when items are
// ready, and false at once when none are and no task runs. Otherwise it waits: it returns true once
// a task ends with items or wake receives, and false once every task has ended without any. A nil
// wake never wakes it. When ctx is done, Wait returns an error matching ctx's, even if items are
// ready or a wake has come. One goroutine at a time may call Wait.
func (g *Group) Wait(ctx context.Context, wake <-chan struct{}) (bool, error) {
	woke := false
	for {
		running, ready := g.State()
		if err := ctx.Err(); err != nil {
			return false, fmt.Errorf("task: waiting on tasks: %w", err)
		}
		if woke || ready {
			return true, nil
		}
		if running == 0 {
			return false, nil
		}
		select {
		case <-g.signal:
		case <-wake:
			woke = true
		case <-ctx.Done():
		}
	}
}

// Settle waits for every task to end, without cancelling any, and takes the ready items. When ctx
// is done by then, it returns ctx's error and takes none. A done ctx doesn't cut the wait short,
// except as the context the group derives from, whose end cancels the tasks.
func (g *Group) Settle(ctx context.Context) ([]protocol.Item, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.running > 0 {
		g.idle.Wait()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return g.take(), nil
}

// Clean runs the functions that Cleanup registered, all at once, and returns once each has returned. One
// registered meanwhile is run too, and each runs once. It cancels nothing, and Cleanup still takes
// functions afterwards, for the next Clean or Stop.
//
// When functions panic, the others still run, and Clean then panics with the first value. A function that
// calls runtime.Goexit has returned.
func (g *Group) Clean() {
	g.cleaning.Lock()
	defer g.cleaning.Unlock()
	var first sync.Once
	var raised any
	for {
		cleanups := g.takeCleanups()
		if len(cleanups) == 0 {
			break
		}
		var wg sync.WaitGroup
		for _, f := range cleanups {
			wg.Go(func() {
				defer func() {
					if r := recover(); r != nil {
						first.Do(func() { raised = r })
					}
				}()
				f()
			})
		}
		wg.Wait()
	}
	if raised != nil {
		panic(raised)
	}
}

func (g *Group) takeCleanups() []func() {
	g.mu.Lock()
	defer g.mu.Unlock()
	cleanups := g.cleanups
	g.cleanups = nil
	return cleanups
}

func (g *Group) cleanup(f func()) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return errors.New("task: the answer has ended")
	}
	g.cleanups = append(g.cleanups, f)
	return nil
}

// Stop cancels the group's context and its tasks, waits until every task has ended and OnEnd has
// returned for each, and then does what Clean does. Start and Cleanup refuse from then on. Stop may be
// called more than once.
func (g *Group) Stop() {
	g.mu.Lock()
	g.stopped = true
	g.mu.Unlock()
	g.cancel()
	g.wg.Wait()
	g.Clean()
}

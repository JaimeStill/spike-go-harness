package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

var errGoexit = errors.New("agent: a source, the store, a hook, the policy, a tool, or Await's start called runtime.Goexit")

type delivery struct {
	event   Event
	handled chan struct{}
}

type taskEnds struct {
	ready chan struct{}

	mu     sync.Mutex
	queue  []TaskEnd
	closed bool
}

func (q *taskEnds) add(id string, items []protocol.Item) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.queue = append(q.queue, TaskEnd{ID: id, Items: items})
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *taskEnds) next() (TaskEnd, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) == 0 {
		return TaskEnd{}, false
	}
	e := q.queue[0]
	q.queue = q.queue[1:]
	return e, true
}

func (q *taskEnds) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
}

type stream struct {
	cancel     context.CancelFunc
	deliveries chan delivery
	taskEnds   taskEnds
	ended      chan struct{}

	started  bool
	usage    compact.Totals
	result   Result
	err      error
	panicked any
}

func newStream(cancel context.CancelFunc) *stream {
	return &stream{
		cancel:     cancel,
		deliveries: make(chan delivery),
		taskEnds:   taskEnds{ready: make(chan struct{}, 1)},
		ended:      make(chan struct{}),
		usage:      compact.Totals{},
	}
}

func (s *stream) run(cycle func() (Result, error), end func(), breakOff func() error) {
	defer close(s.ended)
	defer s.guard(func() {
		if s.err == nil && s.panicked == nil {
			return
		}
		if err := breakOff(); err != nil && s.err != nil {
			s.err = fmt.Errorf("%w; %w", s.err, err)
		}
	})
	defer s.guard(end)
	s.guard(func() { s.result, s.err = cycle() })
}

func (s *stream) guard(step func()) {
	returned := false
	defer func() {
		if returned {
			return
		}
		raised := recover()
		switch {
		case s.panicked != nil:
		case raised != nil:
			s.panicked = raised
		case s.err == nil:
			s.err = errGoexit
		default:
			s.err = fmt.Errorf("%w; %w", s.err, errGoexit)
		}
	}()
	step()
	returned = true
}

func (s *stream) emit(ctx context.Context, e Event) error {
	d := delivery{event: copyEvent(e), handled: make(chan struct{})}
	select {
	case s.deliveries <- d:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-d.handled:
	case <-ctx.Done():
	}
	return ctx.Err()
}

func (s *stream) deliver(ctx context.Context, yield func(Event, error) bool) {
	if !s.forward(ctx, yield) {
		return
	}
	err := s.err
	if done := ctx.Err(); done != nil {
		switch {
		case err == nil:
			err = fmt.Errorf("agent: %w", done)
		case !errors.Is(err, done):
			err = fmt.Errorf("%w: %w", err, done)
		}
	}
	if err == nil {
		yield(copyEvent(AnswerEnd{Outcome: s.result.outcome(), Result: s.result, Usage: s.usage}), nil)
		return
	}
	outcome := session.Failed
	if ctx.Err() != nil {
		outcome = session.Cancelled
	}
	if s.started && !yield(copyEvent(AnswerEnd{Outcome: outcome, Usage: s.usage}), nil) {
		return
	}
	yield(nil, err)
}

func (s *stream) forward(ctx context.Context, yield func(Event, error) bool) bool {
	defer func() {
		s.cancel()
		<-s.ended
		if s.panicked != nil {
			panic(s.panicked)
		}
	}()
	for ended := false; !ended; {
		var d delivery
		select {
		case <-s.taskEnds.ready:
		case d = <-s.deliveries:
		case <-s.ended:
			ended = true
		}
		if !s.forwardTaskEnds(ctx, yield) {
			return false
		}
		if d.event == nil {
			continue
		}
		if ctx.Err() == nil {
			if _, ok := d.event.(AnswerStart); ok {
				s.started = true
			}
			if !yield(d.event, nil) {
				return false
			}
		}
		if ctx.Err() != nil {
			s.cancel()
		}
		close(d.handled)
	}
	return true
}

func (s *stream) forwardTaskEnds(ctx context.Context, yield func(Event, error) bool) bool {
	for {
		e, ok := s.taskEnds.next()
		if !ok {
			return true
		}
		if ctx.Err() == nil && !yield(copyEvent(e), nil) {
			return false
		}
	}
}

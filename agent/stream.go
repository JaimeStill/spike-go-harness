package agent

import (
	"context"
	"errors"
	"fmt"
)

type delivery struct {
	event   Event
	handled chan struct{}
}

type stream struct {
	cancel     context.CancelFunc
	deliveries chan delivery
	ended      chan struct{}

	result   Result
	err      error
	panicked any
}

func newStream(cancel context.CancelFunc) *stream {
	return &stream{cancel: cancel, deliveries: make(chan delivery), ended: make(chan struct{})}
}

func (s *stream) run(cycle func() (Result, error)) {
	defer close(s.ended)
	returned := false
	defer func() {
		if returned {
			return
		}
		if s.panicked = recover(); s.panicked == nil {
			s.err = errors.New("agent: a source, Before, the policy, or a tool called runtime.Goexit")
		}
	}()
	s.result, s.err = cycle()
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
	if err != nil {
		yield(nil, err)
		return
	}
	yield(copyEvent(AnswerEnd{Result: s.result}), nil)
}

func (s *stream) forward(ctx context.Context, yield func(Event, error) bool) bool {
	defer func() {
		s.cancel()
		<-s.ended
		if s.panicked != nil {
			panic(s.panicked)
		}
	}()
	for {
		select {
		case d := <-s.deliveries:
			if ctx.Err() == nil && !yield(d.event, nil) {
				return false
			}
			if ctx.Err() != nil {
				s.cancel()
			}
			close(d.handled)
		case <-s.ended:
			return true
		}
	}
}

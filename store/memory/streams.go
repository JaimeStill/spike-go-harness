package memory

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"sync"

	"github.com/JaimeStill/spike-go-harness/store"
)

var _ store.Streams = (*Streams)(nil)

// Streams is a store.Streams in memory. Its zero value is empty and ready to use, and it must not be
// copied after its first use.
type Streams struct {
	mu      sync.RWMutex
	streams map[string][]store.Stored
}

// Append adds records to the end of stream, which must be at the position at.
func (s *Streams) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	if err := store.ValidateName(stream); err != nil {
		return 0, err
	}
	added := make([]store.Stored, len(records))
	for i, r := range records {
		r.Payload = r.Payload.Clone()
		if err := r.Validate(); err != nil {
			return 0, err
		}
		added[i] = store.Stored{Record: r, Position: at + store.Position(i) + 1}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	stored := s.streams[stream]
	if position := store.Position(len(stored)); at != position {
		return 0, fmt.Errorf("%w: %q is at %d, not %d", store.ErrConflict, stream, position, at)
	}
	if len(added) == 0 {
		return at, nil
	}
	if s.streams == nil {
		s.streams = map[string][]store.Stored{}
	}
	s.streams[stream] = append(stored, added...)
	return at + store.Position(len(added)), nil
}

// Read returns the records of stream after a position. A range yields exactly the records stored
// when it starts, whatever is appended or deleted during it.
func (s *Streams) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	return func(yield func(store.Stored, error) bool) {
		if err := store.ValidateName(stream); err != nil {
			yield(store.Stored{}, err)
			return
		}
		if err := ctx.Err(); err != nil {
			yield(store.Stored{}, err)
			return
		}
		s.mu.RLock()
		stored := s.streams[stream]
		s.mu.RUnlock()
		start := min(max(after, 0), store.Position(len(stored)))
		for _, r := range stored[start:] {
			if err := ctx.Err(); err != nil {
				yield(store.Stored{}, err)
				return
			}
			r.Payload = r.Payload.Clone()
			if !yield(r, nil) {
				return
			}
		}
	}
}

// List returns the names of the streams that start with prefix. A range yields the streams that
// exist when it starts.
func (s *Streams) List(ctx context.Context, prefix string) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		if err := ctx.Err(); err != nil {
			yield("", err)
			return
		}
		for _, name := range s.names(prefix) {
			if err := ctx.Err(); err != nil {
				yield("", err)
				return
			}
			if !yield(name, nil) {
				return
			}
		}
	}
}

func (s *Streams) names(prefix string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var names []string
	for name := range s.streams {
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	return names
}

// Delete deletes stream.
func (s *Streams) Delete(ctx context.Context, stream string) error {
	if err := store.ValidateName(stream); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(s.streams, stream)
	return nil
}

package storetest_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

type (
	appendFunc func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error)
	readFunc   func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error]
	listFunc   func(ctx context.Context, prefix string) iter.Seq2[string, error]
	deleteFunc func(ctx context.Context, name string) error
)

type streams struct {
	append appendFunc
	read   readFunc
	list   listFunc
	delete deleteFunc
}

func (s *streams) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	return s.append(ctx, stream, at, records...)
}

func (s *streams) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	return s.read(ctx, stream, after)
}

func (s *streams) List(ctx context.Context, prefix string) iter.Seq2[string, error] {
	return s.list(ctx, prefix)
}

func (s *streams) Delete(ctx context.Context, stream string) error {
	return s.delete(ctx, stream)
}

func breakStreams(change func(s *streams, m *memory.Streams)) func() store.Streams {
	return func() store.Streams {
		m := new(memory.Streams)
		s := &streams{append: m.Append, read: m.Read, list: m.List, delete: m.Delete}
		change(s, m)
		return s
	}
}

func breakAppend(wrap func(next appendFunc, m *memory.Streams) appendFunc) func() store.Streams {
	return breakStreams(func(s *streams, m *memory.Streams) { s.append = wrap(m.Append, m) })
}

func breakStored(change func(r *store.Stored)) func() store.Streams {
	return breakStreams(func(s *streams, m *memory.Streams) {
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			return func(yield func(store.Stored, error) bool) {
				for r, err := range m.Read(ctx, stream, after) {
					if err == nil {
						change(&r)
					}
					if !yield(r, err) {
						return
					}
				}
			}
		}
	})
}

func length(m *memory.Streams, stream string) store.Position {
	var position store.Position
	for r, err := range m.Read(context.Background(), stream, 0) {
		if err == nil {
			position = r.Position
		}
	}
	return position
}

var brokenStreams = []broken[store.Streams]{
	{name: "never conflicts", failing: "Conflict", backend: breakAppend(func(next appendFunc, m *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, _ store.Position, records ...store.Record) (store.Position, error) {
			return next(ctx, stream, length(m, stream), records...)
		}
	})},
	{name: "conflicts with an error of its own", failing: "Conflict", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			position, err := next(ctx, stream, at, records...)
			if errors.Is(err, store.ErrConflict) {
				err = errors.New("duplicate key")
			}
			return position, err
		}
	})},
	{name: "lets two appends at one position succeed", failing: "ConcurrentAppends", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			position, err := next(ctx, stream, at, records...)
			if errors.Is(err, store.ErrConflict) {
				return next(ctx, stream, at+store.Position(len(records)), records...)
			}
			return position, err
		}
	})},
	{name: "checks no position when no record is appended", failing: "AppendNothing", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			if len(records) == 0 {
				return at, nil
			}
			return next(ctx, stream, at, records...)
		}
	})},
	{name: "stores the records before an invalid one", failing: "InvalidRecord", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			var err error
			for _, r := range records {
				if at, err = next(ctx, stream, at, r); err != nil {
					return 0, err
				}
			}
			return at, nil
		}
	})},
	{name: "shows a read part of an append", failing: "ReadDuringAppends", backend: breakStreams(func(s *streams, m *memory.Streams) {
		ended := make(chan struct{})
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			return func(yield func(store.Stored, error) bool) {
				m.Read(ctx, stream, after)(yield)
				select {
				case ended <- struct{}{}:
				default:
				}
			}
		}
		s.append = func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			at, err := m.Append(ctx, stream, at, records[0])
			if err != nil {
				return 0, err
			}
			for range 2 {
				select {
				case <-ended:
				case <-ctx.Done():
					return 0, ctx.Err()
				}
			}
			return m.Append(ctx, stream, at, records[1:]...)
		}
	})},
	{name: "refuses a large payload", failing: "LargePayload", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			for _, r := range records {
				if len(r.Payload) > 64<<10 {
					return 0, errors.New("token too long")
				}
			}
			return next(ctx, stream, at, records...)
		}
	})},
	{name: "accepts any name", failing: "InvalidName", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			if store.ValidateName(stream) != nil {
				stream = fmt.Sprintf("%x", stream[:min(len(stream), 64)])
			}
			return next(ctx, stream, at, records...)
		}
	})},
	{name: "rounds numbers", failing: "Payloads", backend: breakStored(func(r *store.Stored) {
		var value any
		if json.Unmarshal(r.Payload, &value) == nil {
			r.Payload, _ = json.Marshal(value)
		}
	})},
	{name: "rewrites old versions", failing: "Versions", backend: breakStored(func(r *store.Stored) { r.Version = 3 })},
	{name: "counts positions from 0", failing: "Append", backend: breakStored(func(r *store.Stored) { r.Position-- })},
	{name: "yields its own bytes", failing: "OwnsBytes", backend: func() store.Streams {
		kept := map[store.Position][]byte{}
		return breakStored(func(r *store.Stored) {
			if kept[r.Position] == nil {
				kept[r.Position] = r.Payload
			}
			r.Payload = kept[r.Position]
		})()
	}},
	{name: "reads from the record at the cursor", failing: "ReadAfter", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			return m.Read(ctx, stream, after-1)
		}
	})},
	{name: "reads before the range", failing: "ReadLazily", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			snapshot := new(memory.Streams)
			for r, err := range m.Read(ctx, stream, 0) {
				if err == nil {
					_, _ = snapshot.Append(ctx, stream, r.Position-1, r.Record)
				}
			}
			return snapshot.Read(ctx, stream, after)
		}
	})},
	{name: "holds its lock while a read yields", failing: "CallsInsideRead", stalls: true, backend: breakStreams(func(s *streams, m *memory.Streams) {
		var mu sync.Mutex
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			return func(yield func(store.Stored, error) bool) {
				mu.Lock()
				defer mu.Unlock()
				m.Read(ctx, stream, after)(yield)
			}
		}
		s.append = func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			mu.Lock()
			defer mu.Unlock()
			return m.Append(ctx, stream, at, records...)
		}
	})},
	{name: "leaks a connection when a read is left early", failing: "ReadLeftEarly", stalls: true, backend: breakStreams(func(s *streams, m *memory.Streams) {
		pool := make(chan struct{}, 4)
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			return func(yield func(store.Stored, error) bool) {
				select {
				case pool <- struct{}{}:
				case <-ctx.Done():
					yield(store.Stored{}, ctx.Err())
					return
				}
				for r, err := range m.Read(ctx, stream, after) {
					if !yield(r, err) {
						return
					}
				}
				<-pool
			}
		}
	})},
	{name: "lists by segment", failing: "List", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.list = func(ctx context.Context, prefix string) iter.Seq2[string, error] {
			return m.List(ctx, strings.TrimSuffix(prefix, "/"))
		}
	})},
	{name: "lists an underscore as any character", failing: "List", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.list = func(ctx context.Context, prefix string) iter.Seq2[string, error] {
			return m.List(ctx, strings.TrimSuffix(prefix, "_"))
		}
	})},
	{name: "deletes the streams under a path", failing: "Delete", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.delete = func(ctx context.Context, stream string) error {
			for name, err := range m.List(ctx, stream+"/") {
				if err := errors.Join(err, m.Delete(ctx, name)); err != nil {
					return err
				}
			}
			return m.Delete(ctx, stream)
		}
	})},
	{name: "fails to delete a missing stream", failing: "Delete", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.delete = func(ctx context.Context, stream string) error {
			if length(m, stream) == 0 {
				return store.ErrNotFound
			}
			return m.Delete(ctx, stream)
		}
	})},
	{name: "ignores the context", failing: "Canceled", backend: breakAppend(func(next appendFunc, _ *memory.Streams) appendFunc {
		return func(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
			return next(context.WithoutCancel(ctx), stream, at, records...)
		}
	})},
	{name: "ends a canceled read as if it were whole", failing: "CanceledDuringRange", backend: breakStreams(func(s *streams, m *memory.Streams) {
		s.read = func(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
			return func(yield func(store.Stored, error) bool) {
				for r, err := range m.Read(ctx, stream, after) {
					if err != nil || !yield(r, nil) {
						return
					}
				}
			}
		}
	})},
}

func TestRunStreamsCatches(t *testing.T) {
	catches(t, brokenStreams, storetest.RunStreams)
}

func TestRunStreamsShared(t *testing.T) {
	shared := new(memory.Streams)
	held := store.Record{Kind: "held", Version: 1, Payload: []byte(`"held"`)}
	for _, name := range []string{"storetest", "a"} {
		if _, err := shared.Append(t.Context(), name, 0, held); err != nil {
			t.Fatal(err)
		}
	}
	storetest.RunStreams(t, func(*testing.T) store.Streams { return shared })
	var left []string
	for name, err := range shared.List(t.Context(), "") {
		if err != nil {
			t.Fatal(err)
		}
		left = append(left, name)
	}
	slices.Sort(left)
	if want := []string{"a", "storetest"}; !slices.Equal(left, want) || length(shared, "a") != 1 || length(shared, "storetest") != 1 {
		t.Errorf("after the suite the store holds %q, want %q as they were before", left, want)
	}
}

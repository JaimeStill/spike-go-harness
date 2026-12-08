package storetest

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
)

// RunStreams proves a store.Streams, with one subtest for each behavior of the contract. It calls
// newStreams once for each subtest, and every call may return the same backend.
//
// Every stream it writes is under a random name of its own and is deleted when its subtest ends, so
// the backend may be shared and may hold other streams. One subtest lists every stream it holds.
//
// A subtest that calls the backend concurrently or from the body of a loop fails when the calls
// block, after 30 seconds or half the time go test has left.
func RunStreams(t *testing.T, newStreams func(t *testing.T) store.Streams) {
	t.Helper()
	for _, c := range streamCases {
		t.Run(c.name, func(t *testing.T) {
			c.check(&streamSuite{T: t, Streams: newStreams(t), prefix: newPrefix()})
		})
	}
}

var streamCases = []struct {
	name  string
	check func(s *streamSuite)
}{
	{"Append", checkAppend},
	{"AppendMany", checkAppendMany},
	{"AppendNothing", checkAppendNothing},
	{"Conflict", checkConflict},
	{"InvalidRecord", checkInvalidRecord},
	{"InvalidName", checkStreamInvalidName},
	{"LongName", checkStreamLongName},
	{"Versions", checkVersions},
	{"Payloads", checkPayloads},
	{"LargePayload", checkLargePayload},
	{"OwnsBytes", checkStreamOwnsBytes},
	{"ReadAfter", checkReadAfter},
	{"ReadLazily", checkReadLazily},
	{"ReadLeftEarly", checkReadLeftEarly},
	{"CallsInsideRead", checkCallsInsideRead},
	{"List", checkList},
	{"ListLazily", checkListLazily},
	{"CallsInsideList", checkCallsInsideList},
	{"Delete", checkStreamDelete},
	{"Canceled", checkStreamCanceled},
	{"CanceledDuringRange", checkCanceledDuringRange},
	{"ConcurrentAppends", checkConcurrentAppends},
	{"ReadDuringAppends", checkReadDuringAppends},
}

type streamSuite struct {
	*testing.T
	store.Streams
	prefix string
}

func (s *streamSuite) stream(name string) string {
	name = s.prefix + name
	s.Cleanup(func() {
		within(s.T, fmt.Sprintf("deleting %q at the end", name), func(ctx context.Context) error {
			return s.Delete(ctx, name)
		})
	})
	return name
}

func (s *streamSuite) append(stream string, at store.Position, records ...store.Record) {
	s.Helper()
	position, err := s.Append(s.Context(), stream, at, records...)
	if err != nil {
		s.Fatalf("Append(%q, %d) of %d records: %v", stream, at, len(records), err)
	}
	if want := at + store.Position(len(records)); position != want {
		s.Fatalf("Append(%q, %d) of %d records = %d, want %d", stream, at, len(records), position, want)
	}
}

func (s *streamSuite) read(stream string, after store.Position) []store.Stored {
	s.Helper()
	stored, err := collect(s.Read(s.Context(), stream, after))
	if err != nil {
		s.Fatalf("Read(%q, %d): %v", stream, after, err)
	}
	return stored
}

func (s *streamSuite) list(prefix string) []string {
	s.Helper()
	names, err := collect(s.List(s.Context(), prefix))
	if err != nil {
		s.Fatalf("List(%q): %v", prefix, err)
	}
	slices.Sort(names)
	return names
}

func (s *streamSuite) holds(stream string, records ...store.Record) {
	s.Helper()
	s.same(fmt.Sprintf("Read(%q, 0)", stream), s.read(stream, 0), 0, records)
}

func (s *streamSuite) same(what string, got []store.Stored, after store.Position, want []store.Record) {
	s.Helper()
	if err := compare(got, after, want); err != nil {
		s.Errorf("%s: %v", what, err)
	}
}

func compare(got []store.Stored, after store.Position, want []store.Record) error {
	if len(got) != len(want) {
		return fmt.Errorf("%d records, want %d", len(got), len(want))
	}
	var errs []error
	for i, r := range got {
		if position := after + store.Position(i) + 1; r.Position != position {
			errs = append(errs, fmt.Errorf("record %d has position %d, want %d", i, r.Position, position))
		}
		if r.Kind != want[i].Kind || r.Version != want[i].Version {
			errs = append(errs, fmt.Errorf("record %d is %q version %d, want %q version %d", i, r.Kind, r.Version, want[i].Kind, want[i].Version))
		}
		if !equalJSON(r.Payload, want[i].Payload) {
			errs = append(errs, fmt.Errorf("record %d has the payload %.200q, want a value equal to %.200q", i, r.Payload, want[i].Payload))
		}
	}
	return errors.Join(errs...)
}

func (s *streamSuite) fails(what string, err, want error) {
	s.Helper()
	if !errors.Is(err, want) {
		s.Errorf("%s = %v, want an error matching %q", what, err, want)
	}
}

func collect[V any](seq func(yield func(V, error) bool)) ([]V, error) {
	var values []V
	var failed error
	for v, err := range seq {
		if failed != nil {
			return values, fmt.Errorf("the sequence went on after an error: %v", failed)
		}
		if err != nil {
			failed = err
			continue
		}
		values = append(values, v)
	}
	return values, failed
}

func record(n int) store.Record {
	return store.Record{Kind: "note", Version: 1, Payload: fmt.Appendf(nil, `{"n":%d}`, n)}
}

func records(from, to int) []store.Record {
	var all []store.Record
	for n := from; n <= to; n++ {
		all = append(all, record(n))
	}
	return all
}

func equalJSON(a, b jsontext.Value) bool {
	x, errX := decode(a)
	y, errY := decode(b)
	return errX == nil && errY == nil && reflect.DeepEqual(x, y)
}

func decode(v jsontext.Value) (any, error) {
	if !v.IsValid() {
		return nil, errors.New("not one valid JSON value")
	}
	var value any
	d := json.NewDecoder(bytes.NewReader(v))
	d.UseNumber()
	err := d.Decode(&value)
	return exactNumbers(value), err
}

type exactNumber string

func exactNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		if r, ok := new(big.Rat).SetString(v.String()); ok {
			return exactNumber(r.RatString())
		}
	case []any:
		for i := range v {
			v[i] = exactNumbers(v[i])
		}
	case map[string]any:
		for name := range v {
			v[name] = exactNumbers(v[name])
		}
	}
	return value
}

func checkAppend(s *streamSuite) {
	stream, other := s.stream("a"), s.stream("b")
	s.holds(stream)
	s.append(stream, 0, record(1))
	s.append(other, 0, record(9))
	s.append(stream, 1, record(2), record(3))
	s.append(stream, 3, record(4))
	s.holds(stream, records(1, 4)...)
	s.holds(other, record(9))
}

func checkAppendMany(s *streamSuite) {
	stream := s.stream("a")
	s.append(stream, 0, records(1, 1000)...)
	s.append(stream, 1000, record(1001))
	s.holds(stream, records(1, 1001)...)
}

func checkAppendNothing(s *streamSuite) {
	stream := s.stream("a")
	s.append(stream, 0)
	if names := s.list(stream); len(names) != 0 {
		s.Errorf("after an append of no records to a missing stream, List has %q, want none", names)
	}
	_, err := s.Append(s.Context(), stream, 1)
	s.fails("Append of no records at 1 to a missing stream", err, store.ErrConflict)

	s.append(stream, 0, record(1), record(2))
	s.append(stream, 2)
	_, err = s.Append(s.Context(), stream, 1)
	s.fails("Append of no records at 1 to a stream at 2", err, store.ErrConflict)
	s.holds(stream, record(1), record(2))
}

func checkConflict(s *streamSuite) {
	stream := s.stream("a")
	conflicts := func(state string, positions ...store.Position) {
		s.Helper()
		for _, at := range positions {
			_, err := s.Append(s.Context(), stream, at, record(8), record(9))
			s.fails(fmt.Sprintf("Append at %d to %s", at, state), err, store.ErrConflict)
		}
	}
	conflicts("a missing stream", -1, 1, 2)
	s.holds(stream)

	s.append(stream, 0, record(1), record(2), record(3))
	conflicts("a stream at 3", -1, 0, 1, 2, 4, 5)
	s.holds(stream, records(1, 3)...)

	if err := s.Delete(s.Context(), stream); err != nil {
		s.Fatalf("Delete: %v", err)
	}
	conflicts("a deleted stream", 1, 3, 4)
	s.holds(stream)
	s.append(stream, 0, record(4))
	s.holds(stream, record(4))
}

func checkInvalidRecord(s *streamSuite) {
	stream := s.stream("a")
	s.append(stream, 0, record(1))
	for what, invalid := range map[string]store.Record{
		"no kind":            {Version: 1, Payload: jsontext.Value(`{}`)},
		"no version":         {Kind: "note", Payload: jsontext.Value(`{}`)},
		"no payload":         {Kind: "note", Version: 1},
		"a payload cut":      {Kind: "note", Version: 1, Payload: jsontext.Value(`{"n":`)},
		"two payload values": {Kind: "note", Version: 1, Payload: jsontext.Value("{}\n{}")},
	} {
		_, err := s.Append(s.Context(), stream, 1, record(2), invalid, record(3))
		s.fails("Append of a record with "+what, err, store.ErrInvalidRecord)
		s.holds(stream, record(1))
	}
}

func checkStreamInvalidName(s *streamSuite) {
	for _, name := range invalidNames(s.prefix) {
		_, err := s.Append(s.Context(), name, 0, record(1))
		s.fails(fmt.Sprintf("Append to %q", name), err, store.ErrInvalidName)
		if err == nil {
			_ = s.Delete(s.Context(), name)
			continue
		}
		_, err = collect(s.Read(s.Context(), name, 0))
		s.fails(fmt.Sprintf("Read of %q", name), err, store.ErrInvalidName)
		s.fails(fmt.Sprintf("Delete of %q", name), s.Delete(s.Context(), name), store.ErrInvalidName)
	}
}

func checkStreamLongName(s *streamSuite) {
	segment := s.stream(strings.Repeat("a", store.MaxSegment))
	longest := s.stream(strings.TrimPrefix(padded(s.prefix, store.MaxName), s.prefix))
	s.append(segment, 0, record(1))
	s.append(longest, 0, record(2))
	s.holds(segment, record(1))
	s.holds(longest, record(2))
	if got, want := s.list(longest), []string{longest}; !slices.Equal(got, want) {
		s.Errorf("List of the longest name = %q, want %q", got, want)
	}
}

func checkVersions(s *streamSuite) {
	stream := s.stream("a")
	older := []store.Record{
		{Kind: "note", Version: 1, Payload: jsontext.Value(`{"text":"one"}`)},
		{Kind: "note", Version: 2, Payload: jsontext.Value(`{"body":"two"}`)},
		{Kind: "x-unknown.kind_1", Version: 40, Payload: jsontext.Value(`[40]`)},
	}
	newer := []store.Record{
		{Kind: "note", Version: 3, Payload: jsontext.Value(`{"body":{"text":"three"}}`)},
		{Kind: "note", Version: 1, Payload: jsontext.Value(`{"text":"four"}`)},
	}
	s.append(stream, 0, older...)
	s.holds(stream, older...)
	s.append(stream, 3, newer...)
	s.holds(stream, slices.Concat(older, newer)...)
}

func checkPayloads(s *streamSuite) {
	stream := s.stream("a")
	var want []store.Record
	for _, payload := range []string{
		`null`, `true`, `false`, `0`, `""`, `[]`, `{}`,
		`12345678901234567890123`, `0.1234567890123456789`, `-1.5e-7`, `1e30`,
		"{\n\t\"b\": [1, 2, 3],\r\n\t\"a\": null\n}",
		`{"b":1,"a":{"":[{}],"A":2}}`,
		`"line\nbreak \"quoted\" back\\slash /   <&> 'single'"`,
		`"\u0000 \u001f 😀 é �"`,
		`{"\u0000":"\\u0000"}`,
	} {
		want = append(want, store.Record{Kind: "note", Version: 1, Payload: jsontext.Value(payload)})
	}
	s.append(stream, 0, want...)
	s.holds(stream, want...)
}

func checkLargePayload(s *streamSuite) {
	stream := s.stream("a")
	large := record(1)
	large.Payload = jsontext.Value(`"` + strings.Repeat("0123456789abcdef", 1<<17) + `"`)
	s.append(stream, 0, large, record(2))
	s.append(stream, 2, large)
	s.holds(stream, large, record(2), large)
}

func checkStreamOwnsBytes(s *streamSuite) {
	stream := s.stream("a")
	appended := []store.Record{record(1), record(2)}
	s.append(stream, 0, appended...)
	copy(appended[0].Payload, `{"x":0}`)
	appended[1] = record(9)
	s.holds(stream, record(1), record(2))

	for stored, err := range s.Read(s.Context(), stream, 0) {
		if err != nil {
			s.Fatalf("Read: %v", err)
		}
		clear(stored.Payload)
		_ = append(stored.Payload, "overrun"...)
	}
	s.holds(stream, record(1), record(2))
}

func checkReadAfter(s *streamSuite) {
	stream := s.stream("a")
	s.append(stream, 0, records(1, 2)...)
	s.append(stream, 2, records(3, 5)...)
	for after := store.Position(-1); after <= 7; after++ {
		first := min(max(after, 0), 5)
		s.same(fmt.Sprintf("Read after %d", after), s.read(stream, after), first, records(int(first)+1, 5))
	}
	if got := s.read(s.prefix+"missing", 3); len(got) != 0 {
		s.Errorf("Read of a missing stream after 3 has %d records, want none", len(got))
	}
}

func checkReadLazily(s *streamSuite) {
	stream := s.stream("a")
	seq := s.Read(s.Context(), stream, 1)
	for n := 1; n <= 3; n++ {
		s.append(stream, store.Position(n-1), record(n))
		got, err := collect(seq)
		if err != nil {
			s.Fatalf("Read: %v", err)
		}
		s.same(fmt.Sprintf("a range over Read's sequence with the stream at %d", n), got, 1, records(2, n))
	}
}

func checkReadLeftEarly(s *streamSuite) {
	stream := s.stream("a")
	s.append(stream, 0, records(1, 50)...)
	within(s.T, "leaving 200 reads and lists early, then appending", func(ctx context.Context) error {
		for range 200 {
			for stored, err := range s.Read(ctx, stream, 0) {
				if err != nil {
					return err
				}
				if stored.Position == 2 {
					break
				}
			}
			for _, err := range s.List(ctx, s.prefix) {
				if err != nil {
					return err
				}
				break
			}
		}
		_, err := s.Append(ctx, stream, 50, record(51))
		return err
	})
}

func checkCallsInsideRead(s *streamSuite) {
	stream, other := s.stream("a"), s.stream("b")
	s.append(stream, 0, records(1, 3)...)
	within(s.T, "appending, reading, listing, and deleting inside a read", func(ctx context.Context) error {
		for stored, err := range s.Read(ctx, stream, 0) {
			if err != nil {
				return err
			}
			if stored.Position > 3 {
				break
			}
			if _, err := s.Append(ctx, other, stored.Position-1, stored.Record); err != nil {
				return fmt.Errorf("appending to another stream: %w", err)
			}
			if _, err := s.Append(ctx, stream, stored.Position+2, record(int(stored.Position)+3)); err != nil {
				return fmt.Errorf("appending to the stream being read: %w", err)
			}
			for _, name := range []string{stream, other} {
				if _, err := collect(s.Read(ctx, name, 0)); err != nil {
					return fmt.Errorf("reading %q: %w", name, err)
				}
			}
			if _, err := collect(s.List(ctx, s.prefix)); err != nil {
				return fmt.Errorf("listing: %w", err)
			}
			if err := s.Delete(ctx, s.prefix+"missing"); err != nil {
				return fmt.Errorf("deleting: %w", err)
			}
		}
		return nil
	})
	if s.Failed() {
		return
	}
	s.holds(stream, records(1, 6)...)
	s.holds(other, records(1, 3)...)
}

func checkList(s *streamSuite) {
	names := []string{"s/1", "s/1/x", "s/1/x/y", "s/10", "s/1.x", "s/1_x", "s/1-x", "s/2", "t"}
	for i, name := range names {
		s.append(s.stream(name), 0, record(i), record(i))
	}
	for prefix, want := range map[string][]string{
		"":         names,
		"s":        names[:8],
		"s/":       names[:8],
		"s/1":      names[:7],
		"s/1/":     {"s/1/x", "s/1/x/y"},
		"s/1/x":    {"s/1/x", "s/1/x/y"},
		"s/1_":     {"s/1_x"},
		"s/1.":     {"s/1.x"},
		"t":        {"t"},
		"t/":       nil,
		"u":        nil,
		"S":        nil,
		"%":        nil,
		"s/*":      nil,
		"s/../t":   nil,
		"s/1\x00":  nil,
		"s/1\xff":  nil,
		"s//1":     nil,
		"s/1/x/y/": nil,
	} {
		var full []string
		for _, name := range want {
			full = append(full, s.prefix+name)
		}
		slices.Sort(full)
		if got := s.list(s.prefix + prefix); !slices.Equal(got, full) {
			s.Errorf("List(%q) = %q, want %q", s.prefix+prefix, got, full)
		}
	}
	all := s.list("")
	for _, name := range names {
		if !slices.Contains(all, s.prefix+name) {
			s.Errorf("List of an empty prefix lacks %q", s.prefix+name)
		}
	}
}

func checkListLazily(s *streamSuite) {
	seq := s.List(s.Context(), s.prefix)
	for want := 1; want <= 2; want++ {
		s.append(s.stream(fmt.Sprint(want)), 0, record(1))
		got, err := collect(seq)
		if err != nil {
			s.Fatalf("List: %v", err)
		}
		if len(got) != want {
			s.Errorf("a range over List's sequence with %d streams = %q", want, got)
		}
	}
}

func checkCallsInsideList(s *streamSuite) {
	for n := range 20 {
		s.append(s.stream(fmt.Sprintf("a/%d", n)), 0, record(n))
	}
	log := s.stream("log")
	within(s.T, "reading, appending, and deleting inside a list", func(ctx context.Context) error {
		var at store.Position
		for name, err := range s.List(ctx, s.prefix+"a/") {
			if err != nil {
				return err
			}
			stored, err := collect(s.Read(ctx, name, 0))
			if err != nil {
				return fmt.Errorf("reading %q: %w", name, err)
			}
			if len(stored) != 1 {
				return fmt.Errorf("%q has %d records, want 1", name, len(stored))
			}
			if at, err = s.Append(ctx, log, at, stored[0].Record); err != nil {
				return fmt.Errorf("appending: %w", err)
			}
			if err := s.Delete(ctx, name); err != nil {
				return fmt.Errorf("deleting %q: %w", name, err)
			}
		}
		return nil
	})
	if s.Failed() {
		return
	}
	if got := s.list(s.prefix + "a/"); len(got) != 0 {
		s.Errorf("after deleting every stream listed, List = %q, want none", got)
	}
	if got := len(s.read(log, 0)); got != 20 {
		s.Errorf("List yielded %d streams while they were deleted, want 20", got)
	}
}

func checkStreamDelete(s *streamSuite) {
	kept := []string{s.stream("a"), s.stream("a/b/c"), s.stream("a/b2")}
	deleted := s.stream("a/b")
	for _, name := range append(kept, deleted) {
		s.append(name, 0, record(1), record(2))
	}
	for range 2 {
		if err := s.Delete(s.Context(), deleted); err != nil {
			s.Fatalf("Delete: %v", err)
		}
		s.holds(deleted)
		for _, name := range kept {
			s.holds(name, record(1), record(2))
		}
		if got := s.list(s.prefix); !slices.Equal(got, kept) {
			s.Errorf("List after a delete = %q, want %q", got, kept)
		}
	}
	if err := s.Delete(s.Context(), s.prefix+"missing/stream"); err != nil {
		s.Errorf("Delete of a stream never appended to: %v", err)
	}
	s.append(deleted, 0, record(3))
	s.holds(deleted, record(3))
}

func checkStreamCanceled(s *streamSuite) {
	stream, missing := s.stream("a"), s.stream("b")
	s.append(stream, 0, record(1))
	ctx, cancel := context.WithCancel(s.Context())
	cancel()
	for _, name := range []string{stream, missing} {
		at := store.Position(len(s.read(name, 0)))
		_, err := s.Append(ctx, name, at, record(2))
		s.fails(fmt.Sprintf("Append at %d with a canceled context", at), err, context.Canceled)
		_, err = collect(s.Read(ctx, name, 0))
		s.fails(fmt.Sprintf("Read of a stream at %d with a canceled context", at), err, context.Canceled)
		_, err = collect(s.List(ctx, name))
		s.fails(fmt.Sprintf("List of a stream at %d with a canceled context", at), err, context.Canceled)
		s.fails(fmt.Sprintf("Delete of a stream at %d with a canceled context", at), s.Delete(ctx, name), context.Canceled)
	}
	s.holds(stream, record(1))
	s.holds(missing)
}

func checkCanceledDuringRange(s *streamSuite) {
	stream := s.stream("a")
	s.append(stream, 0, records(1, 3)...)
	s.append(s.stream("b"), 0, record(1))
	s.append(s.stream("c"), 0, record(1))

	ctx, cancel := context.WithCancel(s.Context())
	defer cancel()
	stored, err := collect(canceling(s.Read(ctx, stream, 0), cancel))
	s.fails("Read with its context canceled at the first record", err, context.Canceled)
	s.same("Read with its context canceled at the first record", stored, 0, records(1, 1))

	ctx, cancel = context.WithCancel(s.Context())
	defer cancel()
	names, err := collect(canceling(s.List(ctx, s.prefix), cancel))
	s.fails("List with its context canceled at the first name", err, context.Canceled)
	if len(names) != 1 {
		s.Errorf("List with its context canceled at the first name yielded %q, want one name", names)
	}
}

func canceling[V any](seq func(yield func(V, error) bool), cancel context.CancelFunc) func(yield func(V, error) bool) {
	return func(yield func(V, error) bool) {
		seq(func(v V, err error) bool {
			cancel()
			return yield(v, err)
		})
	}
}

func checkConcurrentAppends(s *streamSuite) {
	const rounds, writers = 25, 8
	stream := s.stream("a")
	within(s.T, "concurrent appends", func(ctx context.Context) error {
		var want []store.Record
		for range rounds {
			at := store.Position(len(want))
			errs := make([]error, writers)
			start := make(chan struct{})
			var group sync.WaitGroup
			for w := range writers {
				group.Go(func() {
					<-start
					_, errs[w] = s.Append(ctx, stream, at, record(2*w), record(2*w+1))
				})
			}
			close(start)
			group.Wait()

			winner := slices.Index(errs, nil)
			if winner < 0 {
				return fmt.Errorf("every append at %d failed: %w", at, errors.Join(errs...))
			}
			for w, err := range errs {
				if w != winner && !errors.Is(err, store.ErrConflict) {
					return fmt.Errorf("two appends at %d: one succeeded, and another returned %v, want ErrConflict", at, err)
				}
			}
			want = append(want, record(2*winner), record(2*winner+1))
		}
		stored, err := collect(s.Read(ctx, stream, 0))
		if err != nil {
			return err
		}
		return compare(stored, 0, want)
	})
}

func checkReadDuringAppends(s *streamSuite) {
	const appends, size = 50, 4
	stream := s.stream("a")
	within(s.T, "reading during appends", func(ctx context.Context) error {
		ctx, cancel := context.WithCancel(ctx)
		var failed error
		var writer sync.WaitGroup
		finished := make(chan struct{})
		writer.Go(func() {
			defer close(finished)
			var at store.Position
			for range appends {
				if at, failed = s.Append(ctx, stream, at, records(int(at)+1, int(at)+size)...); failed != nil {
					return
				}
			}
		})
		defer writer.Wait()
		defer cancel()

		seen := 0
		for last := false; !last; {
			select {
			case <-finished:
				last = true
			default:
			}
			stored, err := collect(s.Read(ctx, stream, 0))
			if err != nil {
				return fmt.Errorf("reading: %w", err)
			}
			if len(stored)%size != 0 {
				return fmt.Errorf("a read yielded %d records of appends of %d, want only whole appends", len(stored), size)
			}
			if len(stored) < seen {
				return fmt.Errorf("a read yielded %d records after one that yielded %d", len(stored), seen)
			}
			seen = len(stored)
			if err := compare(stored, 0, records(1, seen)); err != nil {
				return err
			}
		}
		if failed != nil {
			return fmt.Errorf("appending: %w", failed)
		}
		if seen != appends*size {
			return fmt.Errorf("the last read yielded %d records, want %d", seen, appends*size)
		}
		return nil
	})
}

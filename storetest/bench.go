package storetest

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	recoveryTurns = 10
	fillWorkers   = 16
)

var (
	turnCounts    = []int{10, 100, 1000}
	sessionCounts = []int{1, 100, 1000}
	writerCounts  = []int{1, 4, 16, 64}
)

//go:embed session.jsonl
var recorded []byte

var header, turn = decodeRecorded()

// Backend is a store.Streams for BenchStreams to measure, with what it reports of itself.
type Backend struct {
	// Streams is the backend measured.
	Streams store.Streams
	// Size returns the bytes the backend holds, every stream counted. Growth reports the difference
	// that writing its sessions makes, so Size may count what other streams hold. When Size is nil,
	// Growth skips.
	Size func(ctx context.Context) (int64, error)
	// Report reports the backend's own metrics with b.ReportMetric, such as its connection pool's
	// size. BenchStreams calls it at the end of every sub-benchmark that ran. It may be nil.
	Report func(b *testing.B)
}

// BenchStreams measures a store.Streams on synthetic session streams, with one sub-benchmark for
// each axis: Append, Resume, Recovery, Concurrency, and Growth. It calls newBackend once for each
// sub-benchmark, and every call may return the same backend.
//
// Each stream is a session as the session package stores it: a header, then turns. A turn is the
// appends SessionAppends lists: the input, the reply with its two calls, and a tool start and an
// output for each call. Every sub-benchmark runs on that layout, appends=6, and on the layout
// before durability, appends=1, which appends the turn's records at once. A sub-benchmark's op is
// a turn unless it says otherwise.
//
//   - Append/turns=N appends a turn to a stream that holds N turns, and reports ns/append. A stream
//     is filled again, outside the timer, once it has grown by a tenth.
//   - Resume/turns=N reads a stream that holds N turns, from its start (read=full) and after its
//     last position (read=tail); an op is a read, and it reports records/op.
//   - Recovery/sessions=N lists the streams under a prefix that holds N sessions of 10 turns, and
//     reads each in full, as finding unfinished sessions does; an op is the whole scan.
//   - Concurrency/writers=N runs N writers at once, each on its own stream. It reports turns/s, and
//     ns/append, the mean time an append takes.
//   - Growth/turns=N writes sessions of N turns, an op being a session, and reports B/session, the
//     growth of Backend.Size, beside payload-B/session, the bytes of the payloads alone.
//
// Every stream it writes is under a random name of its own and is deleted when its sub-benchmark
// ends, so the backend may be shared and may hold other streams. Filling the streams is outside the
// timer.
func BenchStreams(b *testing.B, newBackend func(b *testing.B) Backend) {
	b.Helper()
	axis := func(name string, cases func(l layout, run func(name string, f func(b *bench)))) {
		b.Run(name, func(b *testing.B) {
			for _, l := range layouts() {
				cases(l, func(name string, f func(b *bench)) {
					b.Run(name+"/"+l.name, func(b *testing.B) { f(newBench(b, newBackend)) })
				})
			}
		})
	}
	axis("Append", func(l layout, run func(string, func(*bench))) {
		for _, n := range turnCounts {
			run(fmt.Sprintf("turns=%d", n), func(b *bench) { benchAppend(b, l, n) })
		}
	})
	axis("Resume", func(l layout, run func(string, func(*bench))) {
		for _, n := range turnCounts {
			run(fmt.Sprintf("turns=%d/read=full", n), func(b *bench) { benchResume(b, l, n, false) })
			run(fmt.Sprintf("turns=%d/read=tail", n), func(b *bench) { benchResume(b, l, n, true) })
		}
	})
	axis("Recovery", func(l layout, run func(string, func(*bench))) {
		for _, n := range sessionCounts {
			run(fmt.Sprintf("sessions=%d", n), func(b *bench) { benchRecovery(b, l, n) })
		}
	})
	axis("Concurrency", func(l layout, run func(string, func(*bench))) {
		for _, n := range writerCounts {
			run(fmt.Sprintf("writers=%d", n), func(b *bench) { benchConcurrency(b, l, n) })
		}
	})
	axis("Growth", func(l layout, run func(string, func(*bench))) {
		for _, n := range turnCounts {
			run(fmt.Sprintf("turns=%d", n), func(b *bench) { benchGrowth(b, l, n) })
		}
	})
}

// SessionAppends returns the appends of a session that holds turns turns, in order: the header's,
// then six for each turn, the input, the reply with its two calls, and a tool start and an output
// for each call. Each call returns records of its own.
//
// The records are in session.jsonl beside this file, copied from a session that the walk-through
// in this repository's internal/walkthrough stored with `crash safe` and then `continue`: a
// question answered by two calls that ran, build and upload. No lab session was on disk to take
// them from. Their payloads are 2,151 bytes a turn: the input 233, the reply 847, the tool starts
// 236 each, and the outputs 299 and 300.
func SessionAppends(turns int) [][]store.Record {
	appends := layout{turn: turn}.session(turns)
	for i, records := range appends {
		appends[i] = slices.Clone(records)
		for j := range records {
			appends[i][j].Payload = bytes.Clone(records[j].Payload)
		}
	}
	return appends
}

type layout struct {
	name string
	turn [][]store.Record
}

func layouts() []layout {
	var whole []store.Record
	for _, a := range turn {
		whole = append(whole, a...)
	}
	return []layout{
		{fmt.Sprintf("appends=%d", len(turn)), turn},
		{"appends=1", [][]store.Record{whole}},
	}
}

func (l layout) records() int {
	n := 0
	for _, a := range l.turn {
		n += len(a)
	}
	return n
}

func (l layout) session(turns int) [][]store.Record {
	appends := [][]store.Record{{header}}
	for range turns {
		appends = append(appends, l.turn...)
	}
	return appends
}

type bench struct {
	*testing.B
	Backend
	prefix string
}

func newBench(b *testing.B, newBackend func(b *testing.B) Backend) *bench {
	return &bench{B: b, Backend: newBackend(b), prefix: "storebench/" + strings.ToLower(rand.Text()) + "/"}
}

func (b *bench) stream(name string) string {
	name = b.prefix + name
	b.Cleanup(func() {
		if err := b.Streams.Delete(context.WithoutCancel(b.Context()), name); err != nil {
			b.Errorf("deleting %q at the end: %v", name, err)
		}
	})
	return name
}

func (b *bench) report() {
	if b.Report != nil {
		b.Report(b.B)
	}
}

func (b *bench) append(stream string, at store.Position, records []store.Record) store.Position {
	position, err := b.Streams.Append(b.Context(), stream, at, records...)
	if err != nil {
		b.Fatalf("Append(%q, %d) of %d records: %v", stream, at, len(records), err)
	}
	return position
}

func (b *bench) fill(stream string, appends [][]store.Record) store.Position {
	position, err := fill(b.Context(), b.Streams, stream, appends)
	if err != nil {
		b.Fatal(err)
	}
	return position
}

func (b *bench) fillAll(streams []string, appends [][]store.Record) {
	next := make(chan string)
	errs := make(chan error, len(streams))
	var wg sync.WaitGroup
	for range min(fillWorkers, len(streams)) {
		wg.Go(func() {
			for stream := range next {
				_, err := fill(b.Context(), b.Streams, stream, appends)
				errs <- err
			}
		})
	}
	for _, stream := range streams {
		next <- stream
	}
	close(next)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			b.Fatal(err)
		}
	}
}

func fill(ctx context.Context, s store.Streams, stream string, appends [][]store.Record) (store.Position, error) {
	var at store.Position
	for _, records := range appends {
		position, err := s.Append(ctx, stream, at, records...)
		if err != nil {
			return at, fmt.Errorf("filling %q at %d: %w", stream, at, err)
		}
		at = position
	}
	return at, nil
}

func (b *bench) count(stream string, after store.Position) int {
	n := 0
	for _, err := range b.Streams.Read(b.Context(), stream, after) {
		if err != nil {
			b.Fatalf("Read(%q, %d): %v", stream, after, err)
		}
		n++
	}
	return n
}

func benchAppend(b *bench, l layout, turns int) {
	stream := b.stream("session")
	start := l.session(turns)
	at := b.fill(stream, start)
	grown, refill := 0, max(1, turns/10)
	for b.Loop() {
		if grown == refill {
			b.StopTimer()
			if err := b.Streams.Delete(b.Context(), stream); err != nil {
				b.Fatal(err)
			}
			at = b.fill(stream, start)
			grown = 0
			b.StartTimer()
		}
		for _, records := range l.turn {
			at = b.append(stream, at, records)
		}
		grown++
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(l.turn)), "ns/append")
	b.report()
}

func benchResume(b *bench, l layout, turns int, tail bool) {
	stream := b.stream("session")
	end := b.fill(stream, l.session(turns))
	var after store.Position
	want := int(end)
	if tail {
		after, want = end, 0
	}
	for b.Loop() {
		if n := b.count(stream, after); n != want {
			b.Fatalf("Read(%q, %d) yielded %d records, want %d", stream, after, n, want)
		}
	}
	b.ReportMetric(float64(want), "records/op")
	b.report()
}

func benchRecovery(b *bench, l layout, sessions int) {
	prefix := "sessions/"
	streams := make([]string, sessions)
	for i := range streams {
		streams[i] = b.stream(fmt.Sprintf("%s%d", prefix, i))
	}
	b.fillAll(streams, l.session(recoveryTurns))
	want := sessions * (1 + recoveryTurns*l.records())
	for b.Loop() {
		found, records := 0, 0
		for name, err := range b.Streams.List(b.Context(), b.prefix+prefix) {
			if err != nil {
				b.Fatalf("List(%q): %v", b.prefix+prefix, err)
			}
			found++
			records += b.count(name, 0)
		}
		if found != sessions || records != want {
			b.Fatalf("found %d sessions of %d records, want %d of %d", found, records, sessions, want)
		}
	}
	b.ReportMetric(float64(want), "records/op")
	b.report()
}

func benchConcurrency(b *bench, l layout, writers int) {
	streams := make([]string, writers)
	for i := range streams {
		streams[i] = b.stream(fmt.Sprintf("writer-%d", i))
	}
	b.fillAll(streams, l.session(0))
	var remaining, latency atomic.Int64
	remaining.Store(int64(b.N))
	var wg sync.WaitGroup
	failed := make(chan error, writers)
	b.ResetTimer()
	for _, stream := range streams {
		wg.Go(func() {
			at := store.Position(1)
			var took time.Duration
			defer func() { latency.Add(int64(took)) }()
			for remaining.Add(-1) >= 0 {
				for _, records := range l.turn {
					start := time.Now()
					position, err := b.Streams.Append(b.Context(), stream, at, records...)
					took += time.Since(start)
					if err != nil {
						failed <- fmt.Errorf("Append(%q, %d): %w", stream, at, err)
						return
					}
					at = position
				}
			}
		})
	}
	wg.Wait()
	b.StopTimer()
	close(failed)
	for err := range failed {
		b.Fatal(err)
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "turns/s")
	b.ReportMetric(float64(latency.Load())/float64(b.N*len(l.turn)), "ns/append")
	b.report()
}

func benchGrowth(b *bench, l layout, turns int) {
	if b.Size == nil {
		b.Skip("the backend reports no size")
	}
	before := b.size()
	appends := l.session(turns)
	sessions := 0
	for b.Loop() {
		b.fill(b.stream(fmt.Sprintf("session-%d", sessions)), appends)
		sessions++
	}
	b.ReportMetric(float64(b.size()-before)/float64(sessions), "B/session")
	b.ReportMetric(float64(payloadBytes(appends)), "payload-B/session")
	b.report()
}

func (b *bench) size() int64 {
	size, err := b.Size(b.Context())
	if err != nil {
		b.Fatalf("Size: %v", err)
	}
	return size
}

func payloadBytes(appends [][]store.Record) int {
	n := 0
	for _, records := range appends {
		for _, r := range records {
			n += len(r.Payload)
		}
	}
	return n
}

func decodeRecorded() (store.Record, [][]store.Record) {
	var appends [][]store.Record
	for line := range bytes.Lines(recorded) {
		var records []struct {
			Kind    string          `json:"kind"`
			Version int             `json:"version"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(line, &records); err != nil {
			panic(fmt.Sprintf("storetest: session.jsonl: %v", err))
		}
		var batch []store.Record
		for _, r := range records {
			batch = append(batch, store.Record{Kind: r.Kind, Version: r.Version, Payload: jsontext.Value(r.Payload)})
		}
		appends = append(appends, batch)
	}
	return appends[0][0], appends[1:]
}

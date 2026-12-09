package chat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/standards-lab/go-core/event"
)

// source is every event's CloudEvents source.
const source = "/harness-lab"

// Event is one event of the lab's stream: its cursor, its CloudEvents type,
// and the event as a CloudEvents JSON document.
type Event struct {
	// Cursor is the event's place in the stream, which a read resumes after.
	Cursor string
	// Type is the event's CloudEvents type.
	Type string
	// Document is the event in the CloudEvents JSON format.
	Document []byte
}

// feed is the stream's recent events, in a ring the size of its capacity,
// numbered from 1 in the order they were published. A cursor is the
// process's epoch, a dot, and an event's number, so a cursor from another
// process is never taken for one of this one's.
type feed struct {
	mu    sync.Mutex
	epoch string
	next  uint64
	ring  []Event
	start int
	n     int
	wake  chan struct{}
}

func newFeed(capacity int) *feed {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return &feed{
		epoch: hex.EncodeToString(b),
		next:  1,
		ring:  make([]Event, capacity),
		wake:  make(chan struct{}),
	}
}

func (f *feed) cursor(seq uint64) string {
	return f.epoch + "." + strconv.FormatUint(seq, 10)
}

// latest returns the number of the last event published, 0 before any.
func (f *feed) latest() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.next - 1
}

// bounds returns the numbers latest and oldest return, at one moment.
func (f *feed) bounds() (latest, oldest uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.next - 1, f.first()
}

// oldest returns the lowest number a read may resume after: the one before
// the oldest event the ring keeps.
func (f *feed) oldest() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.first()
}

func (f *feed) first() uint64 {
	return f.next - 1 - uint64(f.n)
}

// parse returns the number cursor names, and false when it isn't one of
// this feed's or the ring no longer holds the events after it.
func (f *feed) parse(cursor string) (uint64, bool) {
	epoch, num, ok := strings.Cut(cursor, ".")
	if !ok || epoch != f.epoch {
		return 0, false
	}
	seq, err := strconv.ParseUint(num, 10, 64)
	if err != nil {
		return 0, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if seq < f.first() || seq > f.next-1 {
		return 0, false
	}
	return seq, true
}

// publish adds an event of type typ about the session subject, its data
// encoded as JSON, and wakes every read.
func (f *feed) publish(typ, subject string, data any) {
	body, err := json.Marshal(data)
	if err != nil {
		panic(fmt.Sprintf("chat: encoding a %s event: %v", typ, err))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	seq := f.next
	cursor := f.cursor(seq)
	doc, err := event.EncodeJSON(event.Event{
		ID:              cursor,
		Source:          source,
		Type:            typ,
		Subject:         subject,
		DataContentType: "application/json",
		Time:            time.Now(),
		Data:            body,
	})
	if err != nil {
		panic(fmt.Sprintf("chat: encoding a %s event: %v", typ, err))
	}
	f.next++
	r := Event{Cursor: cursor, Type: typ, Document: doc}
	if f.n < len(f.ring) {
		f.ring[(f.start+f.n)%len(f.ring)] = r
		f.n++
	} else {
		f.ring[f.start] = r
		f.start = (f.start + 1) % len(f.ring)
	}
	close(f.wake)
	f.wake = make(chan struct{})
}

// after returns the events after seq the ring holds, and a channel closed
// at the next publish. It returns false when the ring no longer holds the
// event after seq.
func (f *feed) after(seq uint64) ([]Event, <-chan struct{}, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if seq < f.first() {
		return nil, nil, false
	}
	var out []Event
	for i := int(seq - f.first()); i < f.n; i++ {
		out = append(out, f.ring[(f.start+i)%len(f.ring)])
	}
	return out, f.wake, true
}

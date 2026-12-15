package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"iter"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/store/memory"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

const wait = 5 * time.Second

func service(t *testing.T, events int, reply func(aitest.ChatRequest) aitest.Reply) *chat.Service {
	t.Helper()
	return serviceOver(t, &memory.Streams{}, events, 0, reply)
}

func serviceOver(t *testing.T, streams store.Streams, events, eventBytes int, reply func(aitest.ChatRequest) aitest.Reply) *chat.Service {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply { return reply(req) },
	})
	client, err := ai.New(e.URL(), &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := &chat.Service{Streams: streams, Dir: t.TempDir(), ScratchDir: t.TempDir(), Base: "/api", Models: []chat.Model{{Name: "agent", Client: client}}, Events: events, EventBytes: eventBytes}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return s
}

func types(t *testing.T, s *chat.Service, last string) []event.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var got []event.Event
	found := errors.New("found")
	err := s.Follow(ctx, "", func(e chat.Event) error {
		ce, err := event.DecodeJSON(e.Document)
		if err != nil {
			return err
		}
		got = append(got, ce)
		if ce.Type == last {
			return found
		}
		return nil
	})
	if !errors.Is(err, found) {
		t.Fatalf("Follow = %v before a %s; read %d events", err, last, len(got))
	}
	return got
}

func TestService_ShutdownLeavesTheStreamingReplyIncomplete(t *testing.T) {
	gate := &aitest.Gate{}
	s := service(t, 0, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	})
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	gate.Await(t, 1)
	types(t, s, chat.TypeStreamed)

	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	got := types(t, s, chat.TypeIncomplete)
	if d := got[len(got)-1]; d.Subject != sum.ID || string(d.Data) != `{"call":1}` {
		t.Errorf("incomplete event = %s %s, want the session's call 1", d.Subject, d.Data)
	}
	for _, e := range got {
		if e.Type == chat.TypeDiscarded {
			t.Errorf("the cancelled reply was discarded: %s", e.Data)
		}
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Again"}); !errors.Is(err, chat.ErrStopped) {
		t.Errorf("Send after Shutdown = %v, want ErrStopped", err)
	}
}

func TestService_RefusesACursorTheStreamDropped(t *testing.T) {
	s := service(t, 2, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Hi."} })
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	l, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := s.Create(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	read, both := 0, errors.New("both")
	err = s.Follow(ctx, l.Cursor, func(chat.Event) error {
		if read++; read == 2 {
			return both
		}
		return nil
	})
	if !errors.Is(err, both) {
		t.Fatalf("Follow from the listing's cursor = %v after %d events, want both events kept", err, read)
	}

	if _, err := s.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	err = s.Follow(t.Context(), l.Cursor, func(chat.Event) error { t.Error("an event was delivered"); return nil })
	if !errors.Is(err, chat.ErrUnknownCursor) {
		t.Errorf("Follow from a cursor the stream dropped = %v, want ErrUnknownCursor", err)
	}
}

type refusing struct {
	memory.Streams
	text []byte
}

func (r *refusing) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	for _, rec := range records {
		if bytes.Contains(rec.Payload, r.text) {
			return 0, errors.New("the disk is full")
		}
	}
	return r.Streams.Append(ctx, stream, at, records...)
}

type counting struct {
	store.Streams
	read atomic.Int64
}

func (c *counting) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	return func(yield func(store.Stored, error) bool) {
		for r, err := range c.Streams.Read(ctx, stream, after) {
			if err == nil && strings.HasPrefix(stream, "sessions/") {
				c.read.Add(1)
			}
			if !yield(r, err) {
				return
			}
		}
	}
}

func TestService_AQueuedMessageTheStoreRefusesIsUnsent(t *testing.T) {
	gate := &aitest.Gate{}
	st := &counting{Streams: &refusing{text: []byte("Two")}}
	s := serviceOver(t, st, 0, 0, func(aitest.ChatRequest) aitest.Reply {
		const call = `{"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call-1","type":"function","function":{"name":"look","arguments":"{}"}}]}}]}`
		const end = `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`
		return aitest.RawReply{Frames: []aitest.Frame{{Data: call}, {Data: end}, {Data: "[DONE]"}}, Hold: gate, HoldAfter: 1}
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "One"}); err != nil {
		t.Fatal(err)
	}
	gate.Await(t, 1)
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Two"}); err != nil {
		t.Fatal(err)
	}
	gate.Open()

	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var last chat.Summary
	failed := errors.New("failed")
	err = s.Follow(ctx, "", func(e chat.Event) error {
		ce, err := event.DecodeJSON(e.Document)
		if err != nil || ce.Type != chat.TypeUpdated {
			return err
		}
		last = chat.Summary{}
		if err := json.Unmarshal(ce.Data, &last); err != nil {
			return err
		}
		if last.Failure != "" {
			return failed
		}
		return nil
	})
	if !errors.Is(err, failed) {
		t.Fatalf("Follow = %v before the answer failed; the last summary is %+v", err, last)
	}
	if want := []chat.Queued{{Text: "Two"}}; !reflect.DeepEqual(last.Unsent, want) {
		t.Errorf("the failed answer left %+v unsent, want the message that waited", last.Unsent)
	}
	st.read.Store(0)
	ms, err := s.Unsent(t.Context(), sum.ID)
	if err != nil || len(ms) != 1 || ms[0].Text != "Two" {
		t.Errorf("Unsent = %+v, %v; want the message that waited", ms, err)
	}
	if n := st.read.Load(); n != 0 {
		t.Errorf("Unsent read %d of the session's records, want none while the service holds its unsent messages", n)
	}
}

func TestService_UnsentReadsOnlyTheHeaderOfASessionWithNone(t *testing.T) {
	st := &counting{Streams: &memory.Streams{}}
	s := serviceOver(t, st, 0, 0, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Seen."} })
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Look", Images: []string{paddedPNG(t, 1<<10)}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	answered := errors.New("answered")
	err = s.Follow(ctx, "", func(e chat.Event) error {
		if got := summaryOf(t, e); got.ID == sum.ID && got.State == chat.Done && got.Last != "" {
			return answered
		}
		return nil
	})
	if !errors.Is(err, answered) {
		t.Fatalf("Follow = %v before the answer ended", err)
	}

	st.read.Store(0)
	if ms, err := s.Unsent(t.Context(), sum.ID); err != nil || len(ms) != 0 {
		t.Errorf("Unsent = %+v, %v; want none", ms, err)
	}
	if n := st.read.Load(); n != 1 {
		t.Errorf("Unsent read %d of the session's records, want its header alone", n)
	}
	const unknown = "01900000-0000-7000-8000-000000000000"
	if _, err := s.Unsent(t.Context(), unknown); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Unsent of a session the store doesn't hold = %v, want ErrNotFound", err)
	}
}

func firstEvent(t *testing.T, s *chat.Service, after string) (chat.Event, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var first chat.Event
	found := errors.New("found")
	err := s.Follow(ctx, after, func(e chat.Event) error {
		first = e
		return found
	})
	if errors.Is(err, found) {
		return first, nil
	}
	return chat.Event{}, err
}

func summaryOf(t *testing.T, e chat.Event) chat.Summary {
	t.Helper()
	ce, err := event.DecodeJSON(e.Document)
	if err != nil {
		t.Fatal(err)
	}
	var sum chat.Summary
	if ce.Type == chat.TypeUpdated {
		if err := json.Unmarshal(ce.Data, &sum); err != nil {
			t.Fatal(err)
		}
	}
	return sum
}

func TestService_TheStreamDropsItsOldestEventsPastItsBytesAndKeepsTheNewest(t *testing.T) {
	gate := &aitest.Gate{}
	s := serviceOver(t, &memory.Streams{}, 0, 16<<10, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	l, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "One"}); err != nil {
		t.Fatal(err)
	}
	gate.Await(t, 1)
	types(t, s, chat.TypeStreamed)
	if _, err := firstEvent(t, s, l.Cursor); err != nil {
		t.Fatalf("Follow from the listing's cursor = %v while the events fit the budget, want them kept", err)
	}

	large := strings.Repeat("x", 32<<10)
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: large}); err != nil {
		t.Fatal(err)
	}
	oldest, err := firstEvent(t, s, "")
	if err != nil {
		t.Fatal(err)
	}
	if q := summaryOf(t, oldest).Queued; len(q) != 1 || q[0].Text != large {
		t.Errorf("the oldest event kept is %d bytes of %s, want the newest alone, the update that queues the large message", len(oldest.Document), oldest.Type)
	}
	if _, err := firstEvent(t, s, l.Cursor); !errors.Is(err, chat.ErrUnknownCursor) {
		t.Errorf("Follow from the listing's cursor past the budget = %v, want ErrUnknownCursor", err)
	}
}

func paddedPNG(t *testing.T, size int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return protocol.DataURL("image/png", append(b.Bytes(), make([]byte, size-b.Len())...))
}

func TestService_AReaderALargeEventDropsReadsAgainAndSeesEveryItem(t *testing.T) {
	s := serviceOver(t, &memory.Streams{}, 0, 32<<10, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "A square."} })
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	l, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	first, resume, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	read := 0
	go func() {
		ended <- s.Follow(ctx, l.Cursor, func(chat.Event) error {
			if read++; read == 1 {
				close(first)
				<-resume
			}
			return nil
		})
	}()
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	<-first
	url := paddedPNG(t, 1<<10)
	look := "Look" + strings.Repeat("x", 48<<10)
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: look, Images: []string{url}}); err != nil {
		t.Fatal(err)
	}
	var th chat.Thread
	for th.Session.State != chat.Done || len(th.Items) < 2 {
		if ctx.Err() != nil {
			t.Fatalf("the answer didn't end; the thread is %+v", th.Session)
		}
		time.Sleep(10 * time.Millisecond)
		if th, err = s.Read(t.Context(), sum.ID); err != nil {
			t.Fatal(err)
		}
	}
	close(resume)
	if err := <-ended; !errors.Is(err, chat.ErrUnknownCursor) || read != 1 {
		t.Fatalf("the reader's Follow = %v after %d events, want ErrUnknownCursor after the one before the message", err, read)
	}

	got := fmt.Sprint(th.Items)
	if len(th.Items) != 2 || !strings.Contains(got, look) || !slices.Equal(shownImages(t, s, th.Items), []string{url}) || !strings.Contains(got, "A square.") {
		t.Errorf("the reread thread holds %d items, want the message with its image and the reply", len(th.Items))
	}
	resumed, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if err := s.Follow(resumed, th.Cursor, func(chat.Event) error { return nil }); err != nil {
		t.Errorf("Follow from the reread's cursor = %v, want it kept", err)
	}
}

type holding struct {
	memory.Streams
	text    []byte
	once    sync.Once
	held    chan struct{}
	release chan struct{}
}

func (h *holding) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	for _, rec := range records {
		if bytes.Contains(rec.Payload, h.text) {
			h.once.Do(func() { close(h.held) })
			<-h.release
			break
		}
	}
	return h.Streams.Append(ctx, stream, at, records...)
}

func TestService_RefusesAMessagePastTheWaitingLimitCountingThoseHandedOn(t *testing.T) {
	gate := &aitest.Gate{}
	h := &holding{text: []byte("Waiting 1"), held: make(chan struct{}), release: make(chan struct{})}
	s := serviceOver(t, h, 0, 0, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
		}
		return aitest.ChatReply{Text: "Done."}
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "One"}); err != nil {
		t.Fatal(err)
	}
	gate.Await(t, 1)
	for i := range 4 {
		got, err := s.Send(t.Context(), sum.ID, chat.Message{Text: fmt.Sprintf("Waiting %d", i+1)})
		if err != nil || len(got.Queued) != i+1 {
			t.Fatalf("Send of waiting message %d = %d queued, %v; want it queued", i+1, len(got.Queued), err)
		}
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Waiting 5"}); !errors.Is(err, chat.ErrQueueFull) {
		t.Errorf("Send of a fifth waiting message = %v, want ErrQueueFull", err)
	}

	gate.Open()
	select {
	case <-h.held:
	case <-time.After(wait):
		t.Fatal("the next answer never stored the messages that waited")
	}
	_, err = s.Send(t.Context(), sum.ID, chat.Message{Text: "Waiting 5"})
	close(h.release)
	if !errors.Is(err, chat.ErrQueueFull) {
		t.Errorf("Send while the next answer stores the four that waited = %v, want ErrQueueFull", err)
	}
}

func heap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func done(t *testing.T, s *chat.Service, sent chat.Summary) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	found := errors.New("found")
	for {
		err := s.Follow(ctx, "", func(e chat.Event) error {
			if sum := summaryOf(t, e); sum.ID == sent.ID && sum.State == chat.Done && sum.Last > sent.Last {
				return found
			}
			return nil
		})
		switch {
		case errors.Is(err, found):
			return
		case !errors.Is(err, chat.ErrUnknownCursor):
			t.Fatalf("Follow = %v before the session's answer ended", err)
		}
	}
}

func TestService_KeepsNoMediaOfTheSessionsItHasRead(t *testing.T) {
	st, err := jsonl.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := serviceOver(t, st.Streams(), 0, 1, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Seen."} })
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	url := paddedPNG(t, 1<<20)
	images := []string{url, url, url, url}
	before := heap()

	const sent = 3
	for i := range sent {
		running, err := s.Send(t.Context(), sum.ID, chat.Message{Text: fmt.Sprintf("Look %d", i+1), Images: images})
		if err != nil {
			t.Fatal(err)
		}
		done(t, s, running)
	}
	if _, err := s.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	if bs, err := s.Branches(t.Context(), sum.ID); err != nil || len(bs) != 1 || bs[0].Text != "Look 1" || bs[0].Messages != 2*sent {
		t.Fatalf("Branches = %+v, %v; want one branch of %d messages from Look 1", bs, err, 2*sent)
	}
	grown := int64(heap()) - int64(before)
	if stored := int64(sent * len(images) * len(url)); grown > stored/4 {
		t.Errorf("the heap grew by %d MiB after %d MiB of images were stored and read, want it to hold none of them", grown>>20, stored>>20)
	}
}

func TestService_HoldsNoStoredImageOfASessionWhileItsAnswerRuns(t *testing.T) {
	st, err := jsonl.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	const stored = 2
	gate := &aitest.Gate{}
	s := serviceOver(t, st.Streams(), 0, 1, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival > stored {
			return aitest.ChatReply{Text: "Plain.", Hold: gate}
		}
		return aitest.ChatReply{Text: "Seen."}
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	t.Cleanup(gate.Open)
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	url := paddedPNG(t, 1<<20)
	images := []string{url, url, url, url}
	for i := range stored {
		running, err := s.Send(t.Context(), sum.ID, chat.Message{Text: fmt.Sprintf("Look %d", i+1), Images: images})
		if err != nil {
			t.Fatal(err)
		}
		done(t, s, running)
	}
	before := heap()

	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "No images"}); err != nil {
		t.Fatal(err)
	}
	gate.Await(t, 1)
	grown := int64(heap()) - int64(before)
	media := int64(stored * len(images) * len(url))
	t.Logf("the heap grew by %d KiB with %d KiB of images stored", grown>>10, media>>10)
	if grown >= media/4 {
		t.Errorf("the heap grew by %d MiB while an answer ran on a session that stores %d MiB of images, want it to hold none of them", grown>>20, media>>20)
	}

	thread, err := s.Read(t.Context(), sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	if thread.Session.State != chat.Running {
		t.Errorf("the session is %s, want its answer still running", thread.Session.State)
	}
	if got, want := shownImages(t, s, thread.Items), slices.Concat(images, images); !slices.Equal(got, want) {
		t.Errorf("the thread's URLs give %d images, want the %d stored, whole", len(got), len(want))
	}
}

func blobFile(t *testing.T, s *chat.Service, item chat.Item, part int) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(s.ScratchDir, ".artifacts", "blobs", "sessions*", "*", item["id"].(string)+"*", fmt.Sprintf("part-%d.blob", part)))
	if err != nil || len(files) != 1 {
		t.Fatalf("the files of part %d are %q, %v; want one", part, files, err)
	}
	return files[0]
}

func TestService_AFileThatCantBeReadFailsItsOwnURLAlone(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	s := service(t, 0, func(req aitest.ChatRequest) aitest.Reply {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, req.Messages[0].Text)
		return aitest.ChatReply{Text: "Seen."}
	})
	s.Models[0].Images = true
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	lost, kept := paddedPNG(t, 200), paddedPNG(t, 300)
	running, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Look", Images: []string{lost, kept}})
	if err != nil {
		t.Fatal(err)
	}
	done(t, s, running)
	thread, err := s.Read(t.Context(), sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := shownImages(t, s, thread.Items), []string{lost, kept}; !slices.Equal(got, want) {
		t.Fatalf("the thread shows %d images, want both whole", len(got))
	}
	urls := imageURLs(thread.Items)
	if err := os.Remove(blobFile(t, s, thread.Items[0], 1)); err != nil {
		t.Fatal(err)
	}
	if thread, err = s.Read(t.Context(), sum.ID); err != nil || !slices.Equal(imageURLs(thread.Items), urls) {
		t.Errorf("the thread read without a file shows %q, %v; want the same URLs, %q", imageURLs(thread.Items), err, urls)
	}
	wantProblem(t, fetch(t, s, urls[0]), http.StatusNotFound, "chat: a stored file is missing: image")
	if got := dataURL(t, fetch(t, s, urls[1])); got != kept {
		t.Error("the image beside the missing one isn't whole")
	}
	running, err = s.Send(t.Context(), sum.ID, chat.Message{Text: "Again"})
	if err != nil {
		t.Fatal(err)
	}
	done(t, s, running)
	mu.Lock()
	if want := []string{"Look", "Look[image 1 not sent: its file is missing]"}; !slices.Equal(sent, want) {
		t.Errorf("the model was sent the message as %q, want %q", sent, want)
	}
	mu.Unlock()

	file := blobFile(t, s, thread.Items[0], 2)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := fetch(t, s, urls[1]); got.Code != http.StatusInternalServerError || strings.Contains(got.Body.String(), s.ScratchDir) {
		t.Errorf("GET of an image that can't be read = %d %s, want a 500 that names no file", got.Code, got.Body)
	}
	if thread, err = s.Read(t.Context(), sum.ID); err != nil || !slices.Equal(imageURLs(thread.Items), urls) {
		t.Errorf("the thread read with a file that can't be read shows %q, %v; want the same URLs", imageURLs(thread.Items), err)
	}
}

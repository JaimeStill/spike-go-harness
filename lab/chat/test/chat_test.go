package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

const wait = 5 * time.Second

func service(t *testing.T, events int, reply func(aitest.ChatRequest) aitest.Reply) *chat.Service {
	t.Helper()
	return serviceOver(t, &memory.Streams{}, events, reply)
}

func serviceOver(t *testing.T, streams store.Streams, events int, reply func(aitest.ChatRequest) aitest.Reply) *chat.Service {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply { return reply(req) },
	})
	client, err := ai.New(e.URL(), &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := &chat.Service{Streams: streams, Dir: t.TempDir(), ScratchDir: t.TempDir(), Models: []chat.Model{{Name: "agent", Client: client}}, Events: events}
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

func TestService_AQueuedMessageTheStoreRefusesIsUnsent(t *testing.T) {
	gate := &aitest.Gate{}
	s := serviceOver(t, &refusing{text: []byte("Two")}, 0, func(aitest.ChatRequest) aitest.Reply {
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
	if len(last.Unsent) != 1 || last.Unsent[0].Text != "Two" {
		t.Errorf("the failed answer left %+v unsent, want the message that waited", last.Unsent)
	}
}

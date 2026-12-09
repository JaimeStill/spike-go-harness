package chat_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

const wait = 5 * time.Second

func service(t *testing.T, events int, reply func(aitest.ChatRequest) aitest.Reply) *chat.Service {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply { return reply(req) },
	})
	client, err := ai.New(e.URL(), &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := &chat.Service{Dir: t.TempDir(), ScratchDir: t.TempDir(), Models: []chat.Model{{Name: "agent", Client: client}}, Events: events}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return s
}

// types reads the stream from its oldest event until it has read the type
// last, and returns each event's type and data.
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
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Go on", Model: "agent"}); err != nil {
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
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Again", Model: "agent"}); !errors.Is(err, chat.ErrStopped) {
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

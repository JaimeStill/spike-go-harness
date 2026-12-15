package chat_test

import (
	"context"
	"errors"
	"iter"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

type pausing struct {
	memory.Streams
	armed   atomic.Bool
	opened  chan struct{}
	release chan struct{}
	deleted chan struct{}
}

func (p *pausing) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	records := p.Streams.Read(ctx, stream, after)
	if after != 1 || !strings.HasPrefix(stream, "sessions/") || !p.armed.CompareAndSwap(true, false) {
		return records
	}
	return func(yield func(store.Stored, error) bool) {
		var read []store.Stored
		for r, err := range records {
			if err != nil {
				yield(r, err)
				return
			}
			read = append(read, r)
		}
		p.opened <- struct{}{}
		<-p.release
		for _, r := range read {
			if !yield(r, nil) {
				return
			}
		}
	}
}

func (p *pausing) Delete(ctx context.Context, stream string) error {
	err := p.Streams.Delete(ctx, stream)
	if strings.HasPrefix(stream, "sessions/") {
		p.deleted <- struct{}{}
	}
	return err
}

func pausedOver(t *testing.T) (*pausing, stored) {
	t.Helper()
	p := &pausing{opened: make(chan struct{}), release: make(chan struct{}), deleted: make(chan struct{}, 1)}
	s := serviceOver(t, p, 0, 0, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Done."} })
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	sess, err := session.Sessions{Streams: p, ScratchDir: s.ScratchDir}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h := stored{s, sess}
	h.append(t, asked("one"), said("a"), replied(600, 20))
	return p, h
}

func (h stored) lastEvent(t *testing.T) chat.Event {
	t.Helper()
	marker, all := created(t, h.service), errors.New("every event is read")
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var last chat.Event
	err := h.service.Follow(ctx, "", func(e chat.Event) error {
		ce, err := event.DecodeJSON(e.Document)
		switch {
		case err != nil:
			return err
		case ce.Subject == marker:
			return all
		case ce.Subject == h.session.ID():
			last = e
		}
		return nil
	})
	if !errors.Is(err, all) {
		t.Fatalf("Follow = %v before the last event", err)
	}
	return last
}

func TestService_ASettingStoredAsItsSessionChangesPublishesNoEarlierState(t *testing.T) {
	setting := func(t *testing.T, p *pausing, h stored) chan error {
		p.armed.Store(true)
		set := make(chan error, 1)
		go func() {
			_, err := h.service.SetSettings(t.Context(), h.session.ID(), chat.Settings{Model: "agent", Network: true})
			set <- err
		}()
		<-p.opened
		return set
	}
	t.Run("an answer ends", func(t *testing.T) {
		p, h := pausedOver(t)
		set := setting(t, p, h)
		if _, err := h.service.Send(t.Context(), h.session.ID(), chat.Message{Text: "two"}); err != nil {
			t.Fatal(err)
		}
		ended := until(t, h.service, h.session.ID(), "the answer's end", func(sum chat.Summary) bool { return sum.State == chat.Done })
		close(p.release)
		if err := <-set; err != nil {
			t.Fatal(err)
		}
		if got := summaryOf(t, h.lastEvent(t)); got.Last != ended.Last || !got.Settings.Network {
			t.Errorf("the last event gives the last entry %s and the settings %+v, want %s and the network", got.Last, got.Settings, ended.Last)
		}
	})
	t.Run("the session is deleted", func(t *testing.T) {
		p, h := pausedOver(t)
		set := setting(t, p, h)
		if err := h.service.Delete(t.Context(), h.session.ID()); err != nil {
			t.Fatal(err)
		}
		close(p.release)
		if err := <-set; !errors.Is(err, store.ErrNotFound) {
			t.Errorf("SetSettings = %v, want store.ErrNotFound", err)
		}
		if got := h.lastEvent(t); got.Type != chat.TypeDeleted {
			t.Errorf("the last event is %s, want %s", got.Type, chat.TypeDeleted)
		}
	})
}

func TestService_AnEstimateMadeAgainNeverFollowsTheSessionsDeletion(t *testing.T) {
	p, h := pausedOver(t)
	files := &changing{}
	files.write("Steep it.")
	source := &held{Source: skill.FS(files), listing: make(chan struct{}, 1), release: make(chan struct{})}
	library, err := skill.New("lab", []skill.Named{{Name: "kitchen", Source: source}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache")})
	if err != nil {
		t.Fatal(err)
	}
	h.service.Skills = library
	source.holding.Store(true)
	h.summary(t)
	<-source.listing
	p.armed.Store(true)
	close(source.release)
	<-p.opened
	deleted := make(chan error, 1)
	go func() { deleted <- h.service.Delete(t.Context(), h.session.ID()) }()
	<-p.deleted
	close(p.release)
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if err := h.service.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := h.lastEvent(t); got.Type != chat.TypeDeleted {
		t.Errorf("the last event is %s, want %s", got.Type, chat.TypeDeleted)
	}
}

type waiting struct {
	listing chan struct{}
	release chan struct{}
}

func (w *waiting) Tools(context.Context) ([]tool.Tool, error) {
	w.listing <- struct{}{}
	<-w.release
	return nil, nil
}

func TestService_ASessionsSlowToolSourceHoldsNoOtherSession(t *testing.T) {
	_, h := pausedOver(t)
	s, other := h.service, created(t, h.service)
	source := &waiting{listing: make(chan struct{}, 8), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(source.release) })
	defer release()
	s.NetworkTools = []tool.Source{source}
	set := make(chan error, 1)
	go func() {
		_, err := s.SetSettings(t.Context(), h.session.ID(), chat.Settings{Model: "agent", Network: true})
		set <- err
	}()
	<-source.listing
	atOnce(t, "Send to another session", func() (chat.Summary, error) { return s.Send(t.Context(), other, chat.Message{Text: "One"}) })
	until(t, s, other, "the other session's answer", func(sum chat.Summary) bool { return sum.State == chat.Done && sum.Last != "" })
	release()
	if err := <-set; err != nil {
		t.Fatal(err)
	}
}

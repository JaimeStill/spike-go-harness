package chat_test

import (
	"context"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store/memory"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

type held struct {
	skill.Source
	listing chan struct{}
	release chan struct{}
	holding atomic.Bool
}

func (h *held) List(ctx context.Context) ([]skill.Listed, error) {
	if h.holding.Load() {
		h.listing <- struct{}{}
		select {
		case <-h.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return h.Source.List(ctx)
}

type changing struct {
	mu    sync.Mutex
	files fstest.MapFS
}

func (c *changing) write(body string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files = fstest.MapFS{"brew/SKILL.md": {Data: []byte("---\nname: brew\ndescription: Makes tea.\n---\n" + body + "\n")}}
}

func (c *changing) Open(name string) (fs.File, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.files.Open(name)
}

func brewing(t *testing.T, reply func(aitest.ChatRequest) aitest.Reply) (*chat.Service, *held, *changing) {
	t.Helper()
	files := &changing{}
	files.write("Steep it for three minutes.")
	source := &held{Source: skill.FS(files), listing: make(chan struct{}), release: make(chan struct{})}
	library, err := skill.New("lab", []skill.Named{{Name: "kitchen", Source: source}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache"), ListWait: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	s := serviceOver(t, &memory.Streams{}, 0, 0, reply)
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	s.Skills = library
	return s, source, files
}

func TestService_AMessageStoppedWhileTheSkillsAreListedIsLeftUnsent(t *testing.T) {
	var calls atomic.Int64
	s, source, _ := brewing(t, func(aitest.ChatRequest) aitest.Reply {
		calls.Add(1)
		return aitest.ChatReply{Text: "Done."}
	})
	source.holding.Store(true)
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sent := []chat.Message{{Text: "First", Images: []string{paddedPNG(t, 200)}, Skills: []string{"kitchen:brew"}}, {Text: "Second"}}
	for _, m := range sent {
		if _, err := s.Send(t.Context(), sum.ID, m); err != nil {
			t.Fatal(err)
		}
		if m.Text == "First" {
			<-source.listing
		}
	}
	if _, err := s.Stop(t.Context(), sum.ID); err != nil {
		t.Fatal(err)
	}
	if got := settled(t, s, sum.ID); got.State != chat.Done || got.Failure != "" || got.Last != "" {
		t.Errorf("the stopped session is %s, %q, its last entry %q; want it done with nothing stored", got.State, got.Failure, got.Last)
	}
	unsent, err := s.Unsent(t.Context(), sum.ID)
	if want := []chat.Unsent{{Message: sent[0]}, {Message: sent[1]}}; err != nil || !reflect.DeepEqual(unsent, want) {
		t.Errorf("the unsent messages are %+v, error %v; want both, whole, with no reason", unsent, err)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("the model was called %d times, want none", n)
	}
}

func TestService_AMessageThatWaitedIsStoredAheadOfAChangedSkill(t *testing.T) {
	s, source, files := brewing(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			const call = `{"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"skill_load","arguments":"{\"name\":\"kitchen:brew\"}"}}]}}]}`
			return aitest.RawReply{Frames: []aitest.Frame{{Data: call}, {Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`}, {Data: "[DONE]"}}}
		}
		return aitest.ChatReply{Text: "Done."}
	})
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Load it"}); err != nil {
		t.Fatal(err)
	}
	settled(t, s, sum.ID)
	files.write("Steep it for five minutes.")
	source.holding.Store(true)
	for _, text := range []string{"First", "Second"} {
		if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: text}); err != nil {
			t.Fatal(err)
		}
		if text == "First" {
			<-source.listing
		}
	}
	close(source.release)
	settled(t, s, sum.ID)

	th, err := s.Read(t.Context(), sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	shown := line(th.Items)
	if n := len(shown); n != 7 || !slices.Equal(shown[3:5], []string{"First", "Second"}) || !strings.Contains(shown[5], "five minutes") || shown[6] != "Done." {
		t.Errorf("the thread shows %q, want the two messages, then the skill as it is now", shown)
	}
}

func compacted(t *testing.T) stored {
	t.Helper()
	h := storing(t)
	second := h.append(t, asked("one"), said("a"), replied(600, 20), asked("two"))[3].ID
	h.append(t, session.Checkpoint{Summary: "S", First: second, Before: 620, After: 100})
	return h
}

func (h stored) skilled(t *testing.T, source skill.Source) (instructions int) {
	t.Helper()
	library, err := skill.New("lab", []skill.Named{{Name: "kitchen", Source: source}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache"), ListWait: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := library.Answer(t.Context(), h.session, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.service.Skills = library
	return len(answer.Instructions) / 4
}

func TestService_AContextAfterACompactionCountsTheSkills(t *testing.T) {
	h := compacted(t)
	files := &changing{}
	files.write("Steep it.")
	instructions := h.skilled(t, skill.FS(files))
	least := h.summary(t).Usage.Context + instructions
	until(t, h.service, h.session.ID(), "a context that counts the skills", func(sum chat.Summary) bool { return sum.Usage.Context > least })
}

func atOnce[T any](t *testing.T, what string, call func() (T, error)) T {
	t.Helper()
	type result struct {
		value T
		err   error
	}
	returned := make(chan result, 1)
	go func() {
		value, err := call()
		returned <- result{value, err}
	}()
	select {
	case got := <-returned:
		if got.err != nil {
			t.Fatalf("%s = %v", what, got.err)
		}
		return got.value
	case <-time.After(wait):
		t.Fatalf("%s waits on the source that lists its skills", what)
		panic("unreachable")
	}
}

func TestService_NoRequestWaitsOnASourceThatListsSlowly(t *testing.T) {
	h := compacted(t)
	s, id := h.service, h.session.ID()
	files := &changing{}
	files.write("Steep it.")
	source := &held{Source: skill.FS(files), listing: make(chan struct{}, 8), release: make(chan struct{})}
	instructions := h.skilled(t, source)
	source.holding.Store(true)

	read := atOnce(t, "Read", func() (chat.Thread, error) { return s.Read(t.Context(), id) })
	<-source.listing
	bare := read.Session.Usage.Context
	list := atOnce(t, "List", func() (chat.Listing, error) { return s.List(t.Context()) })
	sent := atOnce(t, "Send", func() (chat.Summary, error) { return s.Send(t.Context(), id, chat.Message{Text: "three"}) })
	<-source.listing
	stopped := atOnce(t, "Stop", func() (chat.Summary, error) { return s.Stop(t.Context(), id) })
	for what, sum := range map[string]chat.Summary{"List": list.Sessions[0], "Send": sent, "Stop": stopped} {
		if sum.Usage == nil || sum.Usage.Context != bare {
			t.Errorf("%s gives the usage %+v as the source lists, want the context of %d that Read gave", what, sum.Usage, bare)
		}
	}
	if sum := settled(t, s, id); sum.State != chat.Done {
		t.Errorf("the stopped session is %s, want it done", sum.State)
	}
	if n := len(source.listing); n != 0 {
		t.Errorf("the requests listed the skills %d times more, want one listing beside the answer's", n)
	}

	close(source.release)
	told := until(t, s, id, "a context that counts the skills", func(sum chat.Summary) bool { return sum.Usage.Context > bare+instructions })
	if got := h.summary(t).Usage.Context; got != told.Usage.Context {
		t.Errorf("the context read is %d, want the %d of the stream", got, told.Usage.Context)
	}
}

func TestService_ShutdownEndsTheListingAContextWaitsOn(t *testing.T) {
	h := compacted(t)
	files := &changing{}
	files.write("Steep it.")
	source := &held{Source: skill.FS(files), listing: make(chan struct{}, 8), release: make(chan struct{})}
	h.skilled(t, source)
	source.holding.Store(true)
	atOnce(t, "Read", func() (chat.Thread, error) { return h.service.Read(t.Context(), h.session.ID()) })
	<-source.listing
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	if err := h.service.Shutdown(ctx); err != nil {
		t.Errorf("Shutdown as a source lists = %v, want the listing ended", err)
	}
}

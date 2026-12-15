package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-core/sse"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config/configtest"
)

const eventWait = 5 * time.Second

func model(t *testing.T, reply func(req aitest.ChatRequest) aitest.Reply) *config.Config {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply { return reply(req) },
	})
	cfg := configtest.Config(t)
	cfg.Models.Agent.BaseURL = e.URL()
	return cfg
}

func says(chunks ...string) func(aitest.ChatRequest) aitest.Reply {
	return func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Chunks: chunks} }
}

func do(t *testing.T, ctx context.Context, method, addr, path string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return resp.StatusCode, b
}

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return v
}

func createSession(t *testing.T, addr string) chat.Summary {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions", nil)
	if code != http.StatusCreated {
		t.Fatalf("POST /api/sessions = %d %s, want 201", code, body)
	}
	return decode[chat.Summary](t, body)
}

func sendMessage(t *testing.T, addr, id, text string) {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/messages", chat.Message{Text: text})
	if code != http.StatusAccepted {
		t.Fatalf("POST messages = %d %s, want 202", code, body)
	}
}

func readThread(t *testing.T, addr, id string) chat.Thread {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sessions/%s = %d %s, want 200", id, code, body)
	}
	return decode[chat.Thread](t, body)
}

type delivered struct {
	id    string
	event event.Event
}

type stream struct {
	events chan delivered
	close  func()
}

func follow(t *testing.T, addr, cursor string) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cursor != "" {
		req.Header.Set("Last-Event-ID", cursor)
	}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("GET /api/events: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		b, _ := io.ReadAll(resp.Body)
		cancel()
		t.Fatalf("GET /api/events = %d %s %s, want a 200 event stream", resp.StatusCode, resp.Header.Get("Content-Type"), b)
	}
	s := &stream{events: make(chan delivered, 1024)}
	var once sync.Once
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = resp.Body.Close() }()
		dec := sse.NewDecoder(resp.Body)
		for {
			e, err := dec.Next()
			if err != nil {
				close(s.events)
				return
			}
			ce, err := event.DecodeJSON(e.Data)
			if err != nil {
				t.Errorf("event %q isn't a CloudEvent: %v", e.Data, err)
				close(s.events)
				return
			}
			s.events <- delivered{id: e.ID, event: ce}
		}
	}()
	s.close = func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
	t.Cleanup(s.close)
	return s
}

func (s *stream) until(t *testing.T, what string, match func(delivered) bool) []delivered {
	t.Helper()
	var got []delivered
	timeout := time.After(eventWait)
	for {
		select {
		case d, ok := <-s.events:
			if !ok {
				t.Fatalf("the stream ended before %s; read %s", what, describe(got))
			}
			got = append(got, d)
			if match(d) {
				return got
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s; read %s", what, describe(got))
		}
	}
}

func describe(ds []delivered) string {
	var b strings.Builder
	for _, d := range ds {
		fmt.Fprintf(&b, "\n  %s %s %s", d.id, d.event.Type, d.event.Data)
	}
	return b.String()
}

func stateOf(t *testing.T, d delivered) chat.Summary {
	t.Helper()
	if d.event.Type != chat.TypeUpdated {
		return chat.Summary{}
	}
	return decode[chat.Summary](t, d.event.Data)
}

func settled(t *testing.T, id string, state chat.State) func(delivered) bool {
	moved := false
	return func(d delivered) bool {
		s := stateOf(t, d)
		if d.event.Subject != id || s.ID != id {
			return false
		}
		if s.State != state {
			moved = true
			return false
		}
		return moved
	}
}

func streamedText(t *testing.T, ds []delivered, call int) string {
	t.Helper()
	var b strings.Builder
	for _, d := range ds {
		if d.event.Type == chat.TypeStreamed {
			if delta := decode[chat.Delta](t, d.event.Data); delta.Call == call && delta.Kind == chat.KindText {
				b.WriteString(delta.Text)
			}
		}
	}
	return b.String()
}

func seq(t *testing.T, cursor string) int {
	t.Helper()
	_, n, ok := strings.Cut(cursor, ".")
	v, err := strconv.Atoi(n)
	if !ok || err != nil {
		t.Fatalf("cursor %q has no number", cursor)
	}
	return v
}

func messages(items []chat.Item) []string {
	var out []string
	for _, it := range items {
		if it["type"] != "message" {
			continue
		}
		var text strings.Builder
		parts, _ := it["content"].([]any)
		for _, p := range parts {
			if m, ok := p.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					text.WriteString(s)
				}
			}
		}
		out = append(out, fmt.Sprintf("%s: %s", it["role"], text.String()))
	}
	return out
}

func TestChat_CreatesAndListsSessionsNewestFirst(t *testing.T) {
	r := start(t, model(t, says("Hi.")))
	addr := waitForReady(t, r.log)

	first := createSession(t, addr)
	time.Sleep(2 * time.Millisecond)
	second := createSession(t, addr)
	sendMessage(t, addr, first.ID, "The first question\nwith a second line")
	s := follow(t, addr, "")
	s.until(t, "the first session's answer to end", settled(t, first.ID, chat.Done))

	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sessions = %d %s", code, body)
	}
	l := decode[chat.Listing](t, body)
	if len(l.Sessions) != 2 || l.Sessions[0].ID != second.ID || l.Sessions[1].ID != first.ID {
		t.Fatalf("sessions = %+v, want the second, then the first", l.Sessions)
	}
	if got := l.Sessions[1]; got.Title != "The first question" || got.State != chat.Done {
		t.Errorf("first session = %+v, want its first line as its title, done", got)
	}
	if got := l.Sessions[0]; got.Title != "" || got.State != chat.Done || got.Activity.IsZero() {
		t.Errorf("second session = %+v, want no title, done, with its creation as its activity", got)
	}
	if !l.Sessions[1].Activity.After(l.Sessions[0].Activity) {
		t.Errorf("the first session's activity %v isn't after the second's creation %v", l.Sessions[1].Activity, l.Sessions[0].Activity)
	}
	if l.Cursor == "" {
		t.Error("the listing carries no cursor")
	}
}

func TestChat_AnswersAMessageThroughTheStream(t *testing.T) {
	r := start(t, model(t, says("Hello", " there.")))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")

	sendMessage(t, addr, sum.ID, "Say hello")
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	var states []chat.State
	var committed []string
	for _, d := range got {
		if d.event.Subject != sum.ID {
			t.Errorf("event %s %s has subject %q, want the session's", d.id, d.event.Type, d.event.Subject)
		}
		switch d.event.Type {
		case chat.TypeUpdated:
			states = append(states, stateOf(t, d).State)
		case chat.TypeAppended:
			committed = append(committed, messages(decode[chat.Appended](t, d.event.Data).Items)...)
		}
	}
	if states[0] != chat.Done || states[1] != chat.Running || states[len(states)-1] != chat.Done {
		t.Errorf("states = %v, want done at creation, running, ..., done", states)
	}
	if text := streamedText(t, got, 1); text != "Hello there." {
		t.Errorf("streamed text = %q, want %q", text, "Hello there.")
	}
	if want := []string{"user: Say hello", "assistant: Hello there."}; !slices.Equal(committed, want) {
		t.Errorf("appended messages = %q, want %q", committed, want)
	}
	if running := stateOf(t, got[1]); running.Settings.Model != config.AliasAgent {
		t.Errorf("running summary's settings = %+v, want %q", running.Settings, config.AliasAgent)
	}

	thread := readThread(t, addr, sum.ID)
	if want := []string{"user: Say hello", "assistant: Hello there."}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("thread = %q, want %q", messages(thread.Items), want)
	}
	if thread.Session.State != chat.Done || thread.Session.Title != "Say hello" {
		t.Errorf("thread's session = %+v, want done, titled by its message", thread.Session)
	}
}

type requests struct {
	mu   sync.Mutex
	list []aitest.ChatRequest
}

func (r *requests) add(req aitest.ChatRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, req)
}

func (r *requests) all() []aitest.ChatRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]aitest.ChatRequest(nil), r.list...)
}

func post(t *testing.T, addr, id string, m chat.Message) chat.Summary {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/messages", m)
	if code != http.StatusAccepted {
		t.Fatalf("POST messages %+v = %d %s, want 202", m, code, body)
	}
	return decode[chat.Summary](t, body)
}

func lastUser(req aitest.ChatRequest) string {
	for _, m := range slices.Backward(req.Messages) {
		if m.Role == "user" {
			return m.Text
		}
	}
	return ""
}

func TestChat_AMessageSentMidAnswerJoinsAtTheNextModelCall(t *testing.T) {
	first, second := &aitest.Gate{}, &aitest.Gate{}
	seen := &requests{}
	r := start(t, model(t, func(req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		if req.Arrival == 1 {
			reply := calling(t, fcall{"look", "{}"})
			reply.Hold, reply.HoldAfter = first, 1
			return reply
		}
		return aitest.ChatReply{Chunks: []string{"Both."}, Hold: second}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "One"})
	first.Await(t, 1)

	queued := post(t, addr, sum.ID, chat.Message{Text: "Two"})
	if queued.State != chat.Running || !reflect.DeepEqual(queued.Queued, []chat.Queued{{Text: "Two"}}) {
		t.Fatalf("the second message's summary = %+v, want running with Two queued", queued)
	}
	first.Open()
	second.Await(t, 1)

	thread := readThread(t, addr, sum.ID)
	if want := []string{"user: One", "user: Two"}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("thread before the second model call = %q, want %q: the queued message is stored ahead of the call", messages(thread.Items), want)
	}
	if len(thread.Session.Queued) != 0 {
		t.Errorf("the summary still queues %+v once the message joined", thread.Session.Queued)
	}
	if reqs := seen.all(); len(reqs) != 2 || lastUser(reqs[1]) != "Two" || lastUser(reqs[0]) != "One" {
		t.Errorf("the model's requests end with users %q, want One, then Two at the second call", userTexts(reqs))
	}

	second.Open()
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	cleared := false
	for _, d := range got {
		if d.event.Type == chat.TypeUpdated && d.event.Subject == sum.ID && len(stateOf(t, d).Queued) == 0 && stateOf(t, d).State == chat.Running {
			cleared = true
		}
	}
	if !cleared {
		t.Error("no running summary cleared the queue")
	}
	if want := []string{"user: One", "user: Two", "assistant: Both."}; !slices.Equal(messages(readThread(t, addr, sum.ID).Items), want) {
		t.Errorf("thread = %q, want %q", messages(readThread(t, addr, sum.ID).Items), want)
	}
}

func userTexts(reqs []aitest.ChatRequest) []string {
	var out []string
	for _, r := range reqs {
		out = append(out, lastUser(r))
	}
	return out
}

func TestChat_AMessageHeldWhenTheAnswerEndsStartsTheNext(t *testing.T) {
	gate := &aitest.Gate{}
	seen := &requests{}
	r := start(t, model(t, func(req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		if req.Arrival == 1 {
			return aitest.ChatReply{Chunks: []string{"First", "."}, Hold: gate, HoldAfter: 1}
		}
		return aitest.ChatReply{Chunks: []string{"Second."}}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "One"})
	gate.Await(t, 1)
	post(t, addr, sum.ID, chat.Message{Text: "Two"})
	gate.Open()

	s.until(t, "both answers to end", settled(t, sum.ID, chat.Done))
	want := []string{"user: One", "assistant: First.", "user: Two", "assistant: Second."}
	if got := messages(readThread(t, addr, sum.ID).Items); !slices.Equal(got, want) {
		t.Errorf("thread = %q, want %q", got, want)
	}
	if reqs := seen.all(); len(reqs) != 2 || lastUser(reqs[1]) != "Two" {
		t.Errorf("the model's requests end with users %q, want the held message to start a second answer", userTexts(reqs))
	}
}

func TestChat_StopCancelsTheAnswerAndItsReplyEndsIncomplete(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "Go"})
	gate.Await(t, 1)
	s.until(t, "the streamed text", func(d delivered) bool { return d.event.Type == chat.TypeStreamed })
	post(t, addr, sum.ID, chat.Message{Text: "Then this"})

	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/stop", nil)
	if code != http.StatusAccepted {
		t.Fatalf("POST stop = %d %s, want 202", code, body)
	}
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	var kinds []string
	for _, d := range got {
		switch d.event.Type {
		case chat.TypeIncomplete, chat.TypeDiscarded:
			kinds = append(kinds, d.event.Type+" "+string(d.event.Data))
		}
	}
	if want := []string{chat.TypeIncomplete + ` {"call":1}`}; !slices.Equal(kinds, want) {
		t.Errorf("the reply's end = %q, want %q", kinds, want)
	}
	done := stateOf(t, got[len(got)-1])
	if done.Failure != "" || len(done.Unsent) != 1 || done.Unsent[0].Text != "Then this" {
		t.Errorf("the stopped session = %+v, want no failure and the queued message unsent", done)
	}
	if want := []string{"user: Go"}; !slices.Equal(messages(readThread(t, addr, sum.ID).Items), want) {
		t.Errorf("thread = %q, want %q: the stopped reply isn't stored, nor the message that waited", messages(readThread(t, addr, sum.ID).Items), want)
	}

	gate.Open()
	next := post(t, addr, sum.ID, chat.Message{Text: "Again"})
	if next.State != chat.Running || len(next.Unsent) != 0 {
		t.Errorf("the next message's summary = %+v, want running with nothing unsent", next)
	}
}

func putSettings(t *testing.T, addr, id string, body any) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodPut, addr, "/api/sessions/"+id+"/settings", body)
}

func setSettings(t *testing.T, addr, id string, set chat.Settings) chat.Summary {
	t.Helper()
	code, body := putSettings(t, addr, id, set)
	if code != http.StatusOK {
		t.Fatalf("PUT settings %+v = %d %s, want 200", set, code, body)
	}
	return decode[chat.Summary](t, body)
}

func TestChat_TheSessionsModelPicksTheModel(t *testing.T) {
	agent, frontier := &requests{}, &requests{}
	cfg := model(t, func(req aitest.ChatRequest) aitest.Reply {
		agent.add(req)
		return aitest.ChatReply{Text: "Agent."}
	})
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			frontier.add(req)
			return aitest.ChatReply{Text: "Frontier."}
		},
	})
	cfg.Models.Frontier.BaseURL = e.URL()
	r := start(t, cfg)
	addr := waitForReady(t, r.log)

	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/models", nil)
	if l := decode[chat.ModelList](t, body); code != http.StatusOK || !slices.Equal(l.Models, []chat.Alias{{Name: config.AliasAgent}, {Name: config.AliasFrontier, Images: true}}) {
		t.Errorf("GET /api/models = %d %s, want both aliases, agent first, and only frontier taking images", code, body)
	}

	sum := createSession(t, addr)
	s := follow(t, addr, "")
	set := setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	if set.Settings.Model != config.AliasFrontier {
		t.Errorf("the summary PUT returns = %+v, want frontier", set.Settings)
	}
	running := post(t, addr, sum.ID, chat.Message{Text: "Hi"})
	if running.Settings.Model != config.AliasFrontier {
		t.Errorf("running summary's settings = %+v, want %q", running.Settings, config.AliasFrontier)
	}
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if f, a := frontier.all(), agent.all(); len(f) != 1 || f[0].Model != config.AliasFrontier || len(a) != 0 {
		t.Errorf("frontier got %d requests, agent %d; want the one on frontier, asking for it", len(f), len(a))
	}

	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasAgent})
	post(t, addr, sum.ID, chat.Message{Text: "Again"})
	s.until(t, "the second answer to end", settled(t, sum.ID, chat.Done))
	if a := agent.all(); len(a) != 1 || a[0].Model != config.AliasAgent {
		t.Errorf("agent got %d requests; want the answer after the change on agent", len(a))
	}
	want := []string{"user: Hi", "assistant: Frontier.", "user: Again", "assistant: Agent."}
	if got := messages(readThread(t, addr, sum.ID).Items); !slices.Equal(got, want) {
		t.Errorf("thread = %q, want %q", got, want)
	}
}

func TestChat_ANewSessionTakesTheDefaultSettings(t *testing.T) {
	r := start(t, model(t, says("Hi.")))
	addr := waitForReady(t, r.log)
	want := chat.Settings{Model: config.AliasAgent}
	sum := createSession(t, addr)
	if sum.Settings != want {
		t.Errorf("the new session's settings = %+v, want %+v", sum.Settings, want)
	}
	if got := readThread(t, addr, sum.ID).Session.Settings; got != want {
		t.Errorf("the session read = %+v, want %+v", got, want)
	}
}

func TestChat_ValidatesTheSettingsAndTheMessage(t *testing.T) {
	r := start(t, model(t, says("Hi.")))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	for _, body := range []any{
		chat.Settings{Model: ""},
		chat.Settings{Model: "nope", Network: true},
		map[string]any{"model": config.AliasAgent, "network": true, "other": 1},
	} {
		if code, b := putSettings(t, addr, sum.ID, body); code != http.StatusBadRequest {
			t.Errorf("PUT settings %+v = %d %s, want 400", body, code, b)
		}
	}
	if code, b := putSettings(t, addr, "0190a6f5-0000-7000-8000-000000000000", chat.Settings{Model: config.AliasAgent}); code != http.StatusNotFound {
		t.Errorf("PUT settings of a session the store doesn't hold = %d %s, want 404", code, b)
	}
	if got := readThread(t, addr, sum.ID).Session.Settings; got != (chat.Settings{Model: config.AliasAgent}) {
		t.Errorf("after refused PUTs the settings = %+v, want the defaults", got)
	}
	body := map[string]any{"text": "Hi", "model": config.AliasAgent, "network": true}
	if code, b := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", body); code != http.StatusBadRequest {
		t.Errorf("a message carrying settings = %d %s, want 400", code, b)
	}
}

func TestChat_SettingsAreStoredAndPublishedAndSurviveARestart(t *testing.T) {
	cfg := model(t, says("Hi."))
	cfg.Models.Frontier.BaseURL = cfg.Models.Agent.BaseURL
	first := start(t, cfg)
	addr := waitForReady(t, first.log)
	sum := createSession(t, addr)
	createSession(t, addr)
	s := follow(t, addr, "")
	want := chat.Settings{Model: config.AliasFrontier, Network: true}
	setSettings(t, addr, sum.ID, want)
	got := s.until(t, "the settings' update", func(d delivered) bool {
		return d.event.Subject == sum.ID && stateOf(t, d).Settings == want
	})
	if last := got[len(got)-1]; last.event.Type != chat.TypeUpdated {
		t.Errorf("the settings came in a %s, want %s", last.event.Type, chat.TypeUpdated)
	}
	first.cancel()
	if code := first.exit(t); code != 0 {
		t.Fatalf("Run = %d", code)
	}

	second := start(t, cfg)
	addr = waitForReady(t, second.log)
	if got := readThread(t, addr, sum.ID).Session.Settings; got != want {
		t.Errorf("after a restart the session's settings = %+v, want %+v", got, want)
	}
	_, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions", nil)
	listed := decode[chat.Listing](t, body).Sessions
	if len(listed) != 2 {
		t.Fatalf("the listing holds %d sessions, want 2", len(listed))
	}
	for _, l := range listed {
		w := chat.Settings{Model: config.AliasAgent}
		if l.ID == sum.ID {
			w = want
		}
		if l.Settings != w {
			t.Errorf("the listing's session %s has %+v, want %+v", l.ID, l.Settings, w)
		}
	}
}

func TestChat_SettingsTheLabCantUseTakeTheDefaults(t *testing.T) {
	cfg := model(t, says("Hi."))
	first := start(t, cfg)
	addr := waitForReady(t, first.log)
	unknown, broken := createSession(t, addr), createSession(t, addr)
	first.cancel()
	if code := first.exit(t); code != 0 {
		t.Fatalf("Run = %d", code)
	}
	files := map[string]string{
		unknown.ID: `{"model":"retired","network":true}`,
		broken.ID:  `{"network":true,"model":7}`,
	}
	for id, text := range files {
		if err := os.WriteFile(filepath.Join(cfg.Data.Dir, "settings", id+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	second := start(t, cfg)
	addr = waitForReady(t, second.log)
	if got, want := readThread(t, addr, unknown.ID).Session.Settings, (chat.Settings{Model: config.AliasAgent, Network: true}); got != want {
		t.Errorf("settings naming an alias the lab lacks = %+v, want %+v", got, want)
	}
	if got, want := readThread(t, addr, broken.ID).Session.Settings, (chat.Settings{Model: config.AliasAgent}); got != want {
		t.Errorf("settings that don't parse = %+v, want %+v", got, want)
	}
}

func TestChat_SettingsAreLockedWhileTheAnswerRuns(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Ok."}, Hold: gate}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Look")
	gate.Await(t, 1)
	if code, b := putSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasAgent, Network: true}); code != http.StatusConflict {
		t.Errorf("PUT settings while the answer runs = %d %s, want 409", code, b)
	}
	gate.Open()
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if got := readThread(t, addr, sum.ID).Session.Settings; got.Network {
		t.Errorf("the refused change was stored: %+v", got)
	}
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasAgent, Network: true})
}

func TestChat_DiscardsARepeatedReply(t *testing.T) {
	r := start(t, model(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return aitest.ChatReply{Chunks: []string{"Broken", " off"}, BreakAfter: 1}
		}
		return aitest.ChatReply{Chunks: []string{"Whole."}}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Go")
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	var kinds []string
	retried := false
	for _, d := range got {
		switch d.event.Type {
		case chat.TypeStreamed:
			kinds = append(kinds, "streamed "+decode[chat.Delta](t, d.event.Data).Text)
		case chat.TypeDiscarded:
			kinds = append(kinds, fmt.Sprintf("discarded %d", decode[chat.Reply](t, d.event.Data).Call))
		case chat.TypeAppended:
			if a := decode[chat.Appended](t, d.event.Data); a.Committed != 0 {
				kinds = append(kinds, fmt.Sprintf("committed %d", a.Committed))
			}
		case chat.TypeUpdated:
			retried = retried || stateOf(t, d).Retrying
		}
	}
	if want := []string{"streamed Broken", "discarded 1", "streamed Whole.", "committed 1"}; !slices.Equal(kinds, want) {
		t.Errorf("reply events = %q, want %q", kinds, want)
	}
	if !retried {
		t.Error("no summary said the reply was retrying")
	}
}

func TestChat_AnswerOutlivesItsRequestAndThePage(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Still", " here."}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")

	ctx, cancel := context.WithCancel(t.Context())
	code, body := do(t, ctx, http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", chat.Message{Text: "Stay"})
	cancel()
	if code != http.StatusAccepted {
		t.Fatalf("POST messages = %d %s, want 202", code, body)
	}
	gate.Await(t, 1)
	s.close()
	gate.Open()

	deadline := time.Now().Add(eventWait)
	for {
		thread := readThread(t, addr, sum.ID)
		if thread.Session.State == chat.Done {
			if want := []string{"user: Stay", "assistant: Still here."}; !slices.Equal(messages(thread.Items), want) {
				t.Fatalf("thread = %q, want %q", messages(thread.Items), want)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the answer never ended; session %+v", thread.Session)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestChat_ReconnectResumesFromItsCursorWithNoGap(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"One", " two", " three."}, Hold: gate, HoldAfter: 2}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Count")

	before := s.until(t, "two streamed pieces", func(d delivered) bool { return streamedText(t, []delivered{d}, 1) == " two" })
	if text := streamedText(t, before, 1); text != "One two" {
		t.Fatalf("streamed before the hold = %q, want %q", text, "One two")
	}
	last := before[len(before)-1].id
	s.close()

	thread := readThread(t, addr, sum.ID)
	if want := []string{"user: Count"}; !slices.Equal(messages(thread.Items), want) {
		t.Errorf("thread mid-answer = %q, want %q: the streamed reply isn't stored", messages(thread.Items), want)
	}
	if thread.Session.State != chat.Running {
		t.Errorf("thread mid-answer state = %q, want running", thread.Session.State)
	}

	resumed := follow(t, addr, last)
	gate.Open()
	after := resumed.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	for i, d := range after {
		if seq(t, d.id) != seq(t, last)+1+i {
			t.Fatalf("resumed event %d has cursor %s after %s, want the next in order with no gap; read %s", i, d.id, last, describe(after))
		}
	}
	if text := streamedText(t, after, 1); text != " three." {
		t.Errorf("streamed after resuming = %q, want %q, with nothing repeated", text, " three.")
	}

	reread := follow(t, addr, thread.Cursor)
	again := reread.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if text := streamedText(t, again, 1); text != "One two three." {
		t.Errorf("streamed from the thread's cursor = %q, want the whole reply %q", text, "One two three.")
	}
}

func problemOf(t *testing.T, addr, cursor string) (int, map[string]any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), eventWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Last-Event-ID", cursor)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); strings.HasPrefix(ct, "text/event-stream") {
		return resp.StatusCode, map[string]any{"content-type": ct}
	}
	b, _ := io.ReadAll(resp.Body)
	if ct := resp.Header.Get("Content-Type"); ct != "application/problem+json" {
		return resp.StatusCode, map[string]any{"content-type": ct, "body": string(b)}
	}
	return resp.StatusCode, decode[map[string]any](t, b)
}

func TestChat_RefusesACursorFromBeforeARestart(t *testing.T) {
	cfg := model(t, says("Hi."))
	first := start(t, cfg)
	addr := waitForReady(t, first.log)
	createSession(t, addr)
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sessions = %d", code)
	}
	old := decode[chat.Listing](t, body).Cursor
	if code, p := problemOf(t, addr, old+"0"); code != http.StatusBadRequest || p["type"] != chat.UnknownCursorType {
		t.Errorf("a cursor past the stream's end = %d %v, want 400 %s", code, p, chat.UnknownCursorType)
	}
	first.cancel()
	if code := first.exit(t); code != 0 {
		t.Fatalf("Run = %d", code)
	}

	second := start(t, cfg)
	addr = waitForReady(t, second.log)
	createSession(t, addr)
	createSession(t, addr)
	if code, p := problemOf(t, addr, old); code != http.StatusBadRequest || p["type"] != chat.UnknownCursorType {
		t.Errorf("the first process's cursor = %d %v, want 400 %s", code, p, chat.UnknownCursorType)
	}
	if code, p := problemOf(t, addr, "not a cursor"); code != http.StatusBadRequest || p["type"] != chat.UnknownCursorType {
		t.Errorf("a malformed cursor = %d %v, want 400 %s", code, p, chat.UnknownCursorType)
	}
	_, body = do(t, t.Context(), http.MethodGet, addr, "/api/sessions", nil)
	l := decode[chat.Listing](t, body)
	if len(l.Sessions) != 3 {
		t.Fatalf("after the restart, sessions = %+v, want the three stored", l.Sessions)
	}
	follow(t, addr, l.Cursor)
}

func crashed(t *testing.T, dir, question string) string {
	t.Helper()
	st, err := jsonl.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	sess, err := session.Sessions{Streams: st.Streams()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	msg := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: question}}}
	if _, err := sess.Append(t.Context(), session.Begin{}, session.Item{Item: msg}); err != nil {
		t.Fatal(err)
	}
	return sess.ID()
}

func TestChat_ContinuesAnAnswerACrashCutOff(t *testing.T) {
	agent := &requests{}
	cfg := model(t, func(req aitest.ChatRequest) aitest.Reply {
		agent.add(req)
		return aitest.ChatReply{Text: "Wrong alias."}
	})
	frontier := &requests{}
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			frontier.add(req)
			return aitest.ChatReply{Text: "Picked up."}
		},
	})
	cfg.Models.Frontier.BaseURL = e.URL()
	id := crashed(t, cfg.Data.Dir, "Where was I?")
	r := start(t, cfg)
	addr := waitForReady(t, r.log)

	thread := readThread(t, addr, id)
	if thread.Session.State != chat.Unfinished {
		t.Fatalf("the crashed session's state = %q, want unfinished", thread.Session.State)
	}
	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/messages", chat.Message{Text: "Hello?"})
	if code != http.StatusConflict {
		t.Errorf("a message to the unfinished session = %d %s, want 409", code, body)
	}

	s := follow(t, addr, thread.Cursor)
	setSettings(t, addr, id, chat.Settings{Model: config.AliasFrontier})
	code, body = do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/continue", nil)
	if code != http.StatusAccepted {
		t.Fatalf("POST continue = %d %s, want 202", code, body)
	}
	s.until(t, "the continued answer to end", settled(t, id, chat.Done))
	if want := []string{"user: Where was I?", "assistant: Picked up."}; !slices.Equal(messages(readThread(t, addr, id).Items), want) {
		t.Errorf("thread = %q, want %q", messages(readThread(t, addr, id).Items), want)
	}
	if f, a := frontier.all(), agent.all(); len(f) != 1 || len(a) != 0 {
		t.Errorf("frontier got %d requests, agent %d; want Continue on the session's alias", len(f), len(a))
	}

	code, body = do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/continue", nil)
	if code != http.StatusConflict {
		t.Errorf("continuing a finished session = %d %s, want 409", code, body)
	}
}

func TestChat_ShutdownCancelsTheAnswerAndStoresItsEnd(t *testing.T) {
	gate := &aitest.Gate{}
	cfg := model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Never", " done"}, Hold: gate, HoldAfter: 1}
	})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	sendMessage(t, addr, sum.ID, "Wait")
	gate.Await(t, 1)

	r.cancel()
	if code := r.exit(t); code != 0 {
		t.Fatalf("Run = %d; log %s", code, r.log.String())
	}
	st, err := jsonl.Open(filepath.Join(cfg.Data.Dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	sess, err := session.Sessions{Streams: st.Streams()}.Open(t.Context(), sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Unfinished() {
		t.Fatal("the session is unfinished: shutdown didn't cancel the answer and store its end")
	}
	last, _ := sess.Last()
	if end, ok := last.Data.(session.End); !ok || end.Outcome != session.Cancelled {
		t.Errorf("the session's last entry = %#v, want a cancelled End", last.Data)
	}
}

func TestChat_StoresItsFilesForItsUserAlone(t *testing.T) {
	cfg := model(t, says("Kept."))
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasAgent, Network: true})
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Keep this")
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if _, err := os.Stat(filepath.Join(cfg.Data.Dir, "settings", sum.ID+".json")); err != nil {
		t.Fatalf("the session's settings aren't stored: %v", err)
	}

	files := 0
	err := filepath.WalkDir(cfg.Data.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = 0o700
		} else {
			files++
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s mode = %v, want %v", path, got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Error("the data directory holds no file")
	}
}

func TestChat_RefusesAMessageWithNoModel(t *testing.T) {
	r := start(t, configtest.Config(t))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", chat.Message{Text: "Anyone?"})
	if code != http.StatusServiceUnavailable {
		t.Errorf("a message with no model = %d %s, want 503", code, body)
	}
	if code, _ := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/0190a6f5-0000-7000-8000-000000000000", nil); code != http.StatusNotFound {
		t.Errorf("GET of a session the store doesn't hold = %d, want 404", code)
	}
}

func TestChat_TheAliasesWindowIsWhatTheContextIsGivenIn(t *testing.T) {
	cfg := model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Text: "Hi.", PromptTokens: 900, CompletionTokens: 10, TotalTokens: 910}
	})
	cfg.Models.Frontier.BaseURL = cfg.Models.Agent.BaseURL
	cfg.Models.Agent.Window, cfg.Models.Frontier.Window = new(40_000), new(0)
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	id := createSession(t, addr).ID
	answered(t, follow(t, addr, ""), addr, id, "Hello")
	want := chat.Usage{Context: 910, Window: 40_000, Total: 910, Input: 900, Output: 10}
	if got := readThread(t, addr, id).Session.Usage; got == nil || *got != want {
		t.Errorf("on agent the usage is %+v, want %+v", got, want)
	}
	want.Window = 0
	if got := setSettings(t, addr, id, chat.Settings{Model: config.AliasFrontier}).Usage; got == nil || *got != want {
		t.Errorf("on frontier the usage is %+v, want %+v", got, want)
	}
}

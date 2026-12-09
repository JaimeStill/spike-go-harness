package chat

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

const (
	defaultEvents = 4096
	titleRunes    = 200
)

// The errors a [Service] call fails with, each matched with errors.Is.
var (
	ErrEmpty         = errors.New("chat: the message is empty")
	ErrRunning       = errors.New("chat: the session's answer is running")
	ErrWaiting       = errors.New("chat: the session waits on a person's decisions")
	ErrUnfinished    = errors.New("chat: the session's last answer was cut off; continue it first")
	ErrFinished      = errors.New("chat: the session's last answer ended; there is nothing to continue")
	ErrNoModel       = errors.New("chat: no model alias is configured")
	ErrStopped       = errors.New("chat: the lab is shutting down")
	ErrUnknownCursor = errors.New("chat: the stream doesn't hold the events after the cursor")
)

// State is where a session's answering stands.
type State string

// The states a session is in.
const (
	// Running is a session whose answer runs in this process.
	Running State = "running"
	// Waiting is a session whose answer stopped at calls that wait on a person's decisions.
	Waiting State = "waiting"
	// Unfinished is a session whose answer began and never ended: a crash cut it off.
	Unfinished State = "unfinished"
	// Done is a session with no answer running or owed.
	Done State = "done"
)

// Model is a model alias an answer may call: its name, which is also the
// model the answer asks for, and the client that calls it.
type Model struct {
	Name   string
	Client *ai.Client
}

// Summary is one session as the session list shows it.
type Summary struct {
	// ID is the session's id.
	ID string `json:"id"`
	// Title is the text of the session's first message, cut to its first line; empty before one.
	Title string `json:"title"`
	// State is where the session's answering stands.
	State State `json:"state"`
	// Activity is when the session last changed: its current branch's last entry, or its creation.
	Activity time.Time `json:"activity"`
	// Waiting counts the calls that wait on a person's decisions.
	Waiting int `json:"waiting"`
	// Model names the alias answering, while the session runs.
	Model string `json:"model,omitzero"`
	// Retrying is true while a model call that broke off is sent again.
	Retrying bool `json:"retrying,omitzero"`
	// Failure says why the session's last answer failed; empty when it didn't.
	Failure string `json:"failure,omitzero"`
}

// Listing is the sessions, newest first, and the cursor the stream resumes
// after to follow them.
type Listing struct {
	Sessions []Summary `json:"sessions"`
	Cursor   string    `json:"cursor"`
}

// Thread is one session's items, oldest first, and the cursor the stream
// resumes after to follow it, the running reply's streamed events included.
type Thread struct {
	Session Summary `json:"session"`
	Items   []Item  `json:"items"`
	Cursor  string  `json:"cursor"`
}

type answer struct {
	model    Model
	replying bool
	call     int
	from     uint64
	retrying bool
}

// Service is the lab's chat: the sessions it stores in Dir, the answers
// it runs for them, and the stream of their events. Start opens the store,
// and Shutdown cancels the answers that run and closes it. An answer runs
// under a context the Service owns, never a request's, so only Shutdown
// cancels it.
type Service struct {
	// Dir is the directory the sessions are stored in, under store/, with their scratch under
	// scratch/. It is required.
	Dir string
	// Models are the aliases an answer may call, the preferred first; an answer calls the first.
	// With none, a message is refused with ErrNoModel.
	Models []Model
	// Logger records each answer's failure; nil records none.
	Logger *slog.Logger
	// Events is how many recent events the stream keeps for a read to resume from; zero keeps 4096.
	Events int

	store    *jsonl.Store
	sessions session.Sessions
	feed     *feed
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu       sync.Mutex
	running  map[string]*answer
	failures map[string]string
}

// Start opens the store in Dir, making what is missing with mode 0700, its
// files 0600. It panics when Dir is empty.
func (s *Service) Start(context.Context) error {
	if s.Dir == "" {
		panic("chat: Service.Start requires a Dir")
	}
	st, err := jsonl.Open(filepath.Join(s.Dir, "store"))
	if err != nil {
		return fmt.Errorf("chat: opening the store: %w", err)
	}
	s.store = st
	s.sessions = session.Sessions{Streams: st.Streams(), ScratchDir: filepath.Join(s.Dir, "scratch")}
	s.feed = newFeed(cmp.Or(s.Events, defaultEvents))
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.running = map[string]*answer{}
	s.failures = map[string]string{}
	return nil
}

// Shutdown cancels every answer that runs, waits for each to store its
// end, and closes the store. When ctx ends first, it returns ctx's error and
// leaves the store open.
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return fmt.Errorf("chat: waiting for the answers to end: %w", ctx.Err())
	}
	return s.store.Close()
}

// List returns every session, newest first, with the cursor the stream
// resumes after. A session the store can't read is left out and logged.
func (s *Service) List(ctx context.Context) (Listing, error) {
	cursor := s.snapshot()
	var ids []string
	for id, err := range s.sessions.List(ctx, "") {
		if err != nil {
			return Listing{}, fmt.Errorf("chat: listing the sessions: %w", err)
		}
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int { return strings.Compare(b, a) })
	out := Listing{Sessions: []Summary{}, Cursor: cursor}
	for _, id := range ids {
		sess, err := s.sessions.Open(ctx, id)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) && s.Logger != nil {
				s.Logger.Warn("chat: a session can't be read", "session", id, "error", err)
			}
			continue
		}
		out.Sessions = append(out.Sessions, s.summary(sess))
	}
	return out, nil
}

// Read returns the session with id, its items, and the cursor the stream
// resumes after: the one before the session's running reply's first
// streamed event, when the stream still holds it, so the reply's text so
// far comes again. A session the store doesn't hold is an error matching
// store.ErrNotFound.
func (s *Service) Read(ctx context.Context, id string) (Thread, error) {
	cursor := s.snapshot()
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return Thread{}, err
	}
	return Thread{Session: s.summary(sess), Items: threadItems(sess.Branch()), Cursor: cursor}, nil
}

// Create starts a session with no entries.
func (s *Service) Create(ctx context.Context) (Summary, error) {
	sess, err := s.sessions.Create(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("chat: creating a session: %w", err)
	}
	sum := s.summary(sess)
	s.feed.publish(TypeUpdated, sess.ID(), sum)
	return sum, nil
}

// Send starts an answer to text in the session with id, and returns the
// session as it runs. The answer runs on once Send returns, whatever
// becomes of ctx. A session whose answer runs, waits, or is unfinished
// refuses the message.
func (s *Service) Send(ctx context.Context, id, text string) (Summary, error) {
	if strings.TrimSpace(text) == "" {
		return Summary{}, ErrEmpty
	}
	input := []protocol.Item{protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text}}}}
	return s.start(ctx, id, input, func(sess *session.Session) error {
		if sess.Unfinished() {
			return ErrUnfinished
		}
		return nil
	})
}

// Continue continues the session with id, whose answer a crash cut off,
// with no new input, and returns the session as it runs. A session that
// isn't unfinished refuses it with ErrFinished.
func (s *Service) Continue(ctx context.Context, id string) (Summary, error) {
	return s.start(ctx, id, nil, func(sess *session.Session) error {
		if !sess.Unfinished() {
			return ErrFinished
		}
		return nil
	})
}

// Follow calls each with every event after the cursor after, in order,
// and then with each event as it is published, until ctx ends, when it
// returns nil, or each returns an error, which it returns. An empty after
// starts at the oldest event the stream keeps. A cursor of another process,
// or whose next event the stream no longer keeps, is refused with
// ErrUnknownCursor, before any event or, when the reader falls that far
// behind, after the last it could deliver.
func (s *Service) Follow(ctx context.Context, after string, each func(Event) error) error {
	seq := s.feed.oldest()
	if after != "" {
		var ok bool
		if seq, ok = s.feed.parse(after); !ok {
			return ErrUnknownCursor
		}
	}
	for {
		events, wake, ok := s.feed.after(seq)
		if !ok {
			return ErrUnknownCursor
		}
		for _, e := range events {
			if err := each(e); err != nil {
				return err
			}
		}
		seq += uint64(len(events))
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
		}
	}
}

// snapshot returns the cursor a read of the store pairs with: the stream's
// latest, or the one before the first streamed event of the earliest reply
// still streaming, when the stream still holds it.
func (s *Service) snapshot() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	latest, oldest := s.feed.bounds()
	seq := latest
	for _, a := range s.running {
		if a.replying && a.from < seq {
			seq = a.from
		}
	}
	return s.feed.cursor(max(seq, oldest))
}

// start reserves the session with id for an answer, opens it, refuses it
// when it waits, or as check says, and runs the answer in the background.
func (s *Service) start(ctx context.Context, id string, input []protocol.Item, check func(*session.Session) error) (Summary, error) {
	a, err := s.reserve(id)
	if err != nil {
		return Summary{}, err
	}
	sess, err := s.sessions.Open(ctx, id)
	if err == nil && hasWaiting(sess) {
		err = ErrWaiting
	}
	if err == nil {
		err = check(sess)
	}
	if err != nil {
		s.mu.Lock()
		delete(s.running, id)
		s.mu.Unlock()
		s.wg.Done()
		return Summary{}, err
	}
	sum := s.summary(sess)
	s.feed.publish(TypeUpdated, id, sum)
	go s.run(sess, a, input)
	return sum, nil
}

func (s *Service) reserve(id string) (*answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ctx.Err() != nil:
		return nil, ErrStopped
	case s.running[id] != nil:
		return nil, ErrRunning
	case len(s.Models) == 0:
		return nil, ErrNoModel
	}
	a := &answer{model: s.Models[0]}
	s.running[id] = a
	delete(s.failures, id)
	s.wg.Add(1)
	return a, nil
}

func hasWaiting(sess *session.Session) bool {
	w := sess.Waiting()
	return len(w.Pending)+len(w.Suspended) > 0
}

// summary returns sess as the list shows it, as this process runs it.
func (s *Service) summary(sess *session.Session) Summary {
	id := sess.ID()
	sum := Summary{ID: id, Title: title(sess.Items()), Activity: created(id), State: Done}
	if last, ok := sess.Last(); ok {
		sum.Activity = last.Time
	}
	w := sess.Waiting()
	sum.Waiting = len(w.Pending) + len(w.Suspended)
	s.mu.Lock()
	a := s.running[id]
	if a != nil {
		sum.State, sum.Model, sum.Retrying = Running, a.model.Name, a.retrying
	}
	sum.Failure = s.failures[id]
	s.mu.Unlock()
	switch {
	case a != nil:
	case sum.Waiting > 0:
		sum.State = Waiting
	case sess.Unfinished():
		sum.State = Unfinished
	}
	if sum.Failure == "" && sum.State == Done && lastOutcome(sess) == session.Failed {
		sum.Failure = "The last answer failed."
	}
	return sum
}

// title returns the text of the first user message in items, cut to its
// first line and to titleRunes runes.
func title(items []protocol.Item) string {
	for _, it := range items {
		m, ok := it.(protocol.Message)
		if !ok || m.Role != protocol.RoleUser {
			continue
		}
		for _, p := range m.Content {
			if t, ok := p.(protocol.InputText); ok {
				line, _, _ := strings.Cut(strings.TrimSpace(t.Text), "\n")
				if r := []rune(line); len(r) > titleRunes {
					line = string(r[:titleRunes])
				}
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}

// created returns when the session with id was created, from its UUIDv7's
// milliseconds.
func created(id string) time.Time {
	hex := strings.ReplaceAll(id, "-", "")
	if len(hex) < 12 {
		return time.Time{}
	}
	ms, err := strconv.ParseInt(hex[:12], 16, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

func lastOutcome(sess *session.Session) session.Outcome {
	for _, e := range slices.Backward(sess.Branch()) {
		if end, ok := e.Data.(session.End); ok {
			return end.Outcome
		}
	}
	return ""
}

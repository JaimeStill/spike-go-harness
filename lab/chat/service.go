package chat

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	defaultEvents     = 4096
	defaultEventBytes = 64 << 20
	maxWaiting        = 4
	titleRunes        = 200
)

// The errors a [Service] call fails with, each matched with errors.Is.
var (
	ErrEmpty         = errors.New("chat: the message is empty")
	ErrTooLong       = errors.New("chat: the message's text is larger than 64 KiB")
	ErrSkills        = errors.New("chat: the message's skills can't be sent")
	ErrMedia         = errors.New("chat: the message's images and clips can't be sent")
	ErrRunning       = errors.New("chat: the session's answer is running")
	ErrWaiting       = errors.New("chat: the session waits on a person's decisions")
	ErrUnfinished    = errors.New("chat: the session's last answer was cut off; continue it first")
	ErrFinished      = errors.New("chat: the session's last answer ended; there is nothing to continue")
	ErrNoModel       = errors.New("chat: no model alias is configured")
	ErrUnknownModel  = errors.New("chat: the settings name no model alias the lab is configured with")
	ErrStopped       = errors.New("chat: the lab is shutting down")
	ErrUnknownCursor = errors.New("chat: the stream doesn't hold the events after the cursor")
	ErrNotWaiting    = errors.New("chat: the session waits on no decision")
	ErrDecisions     = errors.New("chat: the decisions don't decide every waiting call exactly once")
	ErrNotBranch     = errors.New("chat: the entry ends no branch of the session")
	ErrNotMessage    = errors.New("chat: the entry isn't a person's message on the session's current branch")
	ErrNotForkable   = errors.New("chat: the entry isn't a person's or the model's message on the session")
	ErrUnknownRule   = errors.New("chat: no rule in force in the session's scope has that id")
	ErrNoPart        = errors.New("chat: the session has no image or clip there")
	ErrNoArtifact    = errors.New("chat: the session has no artifact there")
	ErrNoPage        = errors.New("chat: the artifact's type has no page")
	ErrMissingFile   = errors.New("chat: a stored file is missing")
	ErrCantEdit      = errors.New("chat: the message can't be edited, since files it holds are missing")
	ErrQueueFull     = fmt.Errorf("chat: %d messages already wait to join the answer; send this one once they join", maxWaiting)
)

// The stored rules' scopes: each session's own, nearest, and the lab's.
const (
	sessionScope = "rules/session/"
	labScope     = "rules/lab"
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
// model the answer asks for, the client that calls it, whether it takes
// images and audio clips, and when an answer on it compacts its session's
// context, the window that a [Usage] gives it in included; zero compacts
// nothing. An answer on one that doesn't take a kind sends it none of its
// session's media of that kind, which the session keeps, and hands them to
// [Service].Media when that covers the kind.
type Model struct {
	Name       string
	Client     *ai.Client
	Images     bool
	Audio      bool
	Compaction compact.Settings
}

// Queued is a message that waits, as the page shows it: its text, how many
// images and audio clips it has, the skills it was sent with, and, for one
// left unsent, the Reason that [Unsent] has. A [Summary] gives in this shape
// the messages that wait to join the running answer and those left unsent.
type Queued struct {
	Text   string   `json:"text"`
	Images int      `json:"images,omitzero"`
	Clips  int      `json:"clips,omitzero"`
	Skills []string `json:"skills,omitempty"`
	Reason string   `json:"reason,omitzero"`
}

// Unsent is a message left unsent, whole, as it was sent.
type Unsent struct {
	Message
	// Reason says why the message's skill can't be loaded; empty for a message that came back because its
	// answer was stopped or failed.
	Reason string `json:"reason,omitzero"`
}

// Handoff is what the capability models are being asked about ahead of a
// running answer's next model call: how many images and audio clips.
type Handoff struct {
	Images int `json:"images,omitzero"`
	Clips  int `json:"clips,omitzero"`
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
	// Settings are the session's settings, which its next answer takes.
	Settings Settings `json:"settings"`
	// Queued holds the messages that wait to join the running answer, oldest first, with the one that
	// starts it while its skill loads.
	Queued []Queued `json:"queued,omitempty"`
	// Unsent holds the messages whose skill can't be loaded, each from when it came back, also while
	// the answer runs on, and then those not stored yet when an answer was stopped or failed. Each is
	// added at the end. [Service.Unsent] returns them whole, images and clips included. The next
	// message or edit that starts an answer clears them.
	Unsent []Queued `json:"unsent,omitempty"`
	// Retrying is true while a model call that broke off is sent again.
	Retrying bool `json:"retrying,omitzero"`
	// Handoff is what the capability models are being asked about; nil while no handoff runs.
	Handoff *Handoff `json:"handoff,omitempty"`
	// Failure says why the session's last answer failed; empty when it didn't.
	Failure string `json:"failure,omitzero"`
	// Pending holds the calls that wait on a person's decisions, in the order the branch holds them.
	Pending []Pending `json:"pending,omitempty"`
	// Branches counts the session's branches, as [Service.Branches] lists them.
	Branches int `json:"branches"`
	// Artifacts counts the artifacts on the current branch, those of one name once, as
	// [Service.Artifacts] lists them.
	Artifacts int `json:"artifacts"`
	// Last is the ID of the current branch's last entry; empty when the branch is empty.
	Last string `json:"last,omitzero"`
	// Usage is the tokens the session's context holds and those it used; nil before its first reply.
	Usage *Usage `json:"usage,omitempty"`
	// Origin is where a forked session came from; nil for a session that isn't a fork.
	Origin *Origin `json:"origin,omitempty"`
}

// Pending is a call that waits on a person's decision, as the page shows it.
type Pending struct {
	// Entry is the ID of the call's entry, which its [Decision] names.
	Entry string `json:"entry"`
	// Tool names the called tool.
	Tool string `json:"tool"`
	// Arguments is what the call runs with: a command call's command, or any other call's JSON
	// arguments.
	Arguments string `json:"arguments"`
	// Summary is a command call's description of what its command does; empty for other calls.
	Summary string `json:"summary,omitzero"`
	// Always names what approving the call for good allows; empty when it can't be.
	Always string `json:"always,omitzero"`
}

// Decision is a person's decision on a waiting call, which its Entry names:
// approve it or deny it, a denial with an optional Note the model reads, and
// an approval, when Always is true, for good, which stores the call's rule
// in the session's scope.
type Decision struct {
	Entry   string `json:"entry"`
	Approve bool   `json:"approve"`
	Note    string `json:"note,omitzero"`
	Always  bool   `json:"always,omitzero"`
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
	model     Model
	network   bool
	decisions []agent.Decision
	ended     []protocol.Item
	ctx       context.Context
	cancel    context.CancelFunc
	replying  bool
	call      int
	from      uint64
	retrying  bool
	handoff   media.Handoff
	queue     []Message
	handed    []Message
	starting  bool
	mark      int
}

// Service is the lab's chat: the sessions it stores in Streams, the answers
// it runs for them, and the stream of their events. Start readies it, and
// Shutdown cancels the answers that run; the host owns Streams, and opens
// and closes it. An answer runs under a context the Service owns, never a
// request's, so only Stop or Shutdown cancels it.
//
// Each session has [Settings], stored in Dir apart from Streams: a new
// session's are the first alias with the network off. An answer takes its
// session's settings as they stand when it starts, and is given Tools, or
// NetworkTools when they have the network, and ImageTools as well when its
// model takes images or Media describes them. Every answer is given Skills.
// Ahead of each model call it takes the messages that wait to join it, each
// stored in one append with the skill it was sent with, then loads each skill
// that changed again, and then hands Media the images and clips its model
// doesn't take. Its calls are decided by the rules stored in Streams, the
// session's own scope, rules/session/<id>, nearer than the lab's, rules/lab,
// and by Rules for a call no stored rule matches. An answer that stops at
// calls waiting on a person leaves its session [Waiting] until
// [Service.Decide] decides them.
type Service struct {
	// Streams is the store the sessions and the rules are stored in. It is required.
	Streams store.Streams
	// Dir is the directory each session's settings are stored in, under settings/. It is required.
	Dir string
	// Program names the program whose sessions' scratch is agent/<Program> in the home directory, as
	// session.Sessions has it. Program or ScratchDir is required.
	Program string
	// ScratchDir holds the sessions' scratch in place of the location Program selects.
	ScratchDir string
	// Base is the path the [Routes] are mounted at, such as "/api", which starts the URLs of the images,
	// clips, and artifacts in an [Item]. Empty is the root.
	Base string
	// Tools are the trusted sources of the tools an answer without the network is given.
	Tools []tool.Source
	// NetworkTools are the trusted sources of the tools an answer with the network is given.
	NetworkTools []tool.Source
	// ImageTools are the trusted sources of the tools an answer is given besides, with the network
	// or without it, when its model takes images or Media.Vision describes them.
	ImageTools []tool.Source
	// Skills are the skills every answer is given, listed again as each starts, however it starts:
	// their instructions, their tools, and the hook that loads a changed one again. Its faults are
	// logged to Logger, once its skill.Options has [SkillReports]. Nil gives none.
	Skills *skill.Library
	// Types are the types of artifact that the tools save by. Those with a Show are shown as the page it makes.
	Types artifact.Types
	// Rules decide the calls no stored rule matches; a call none of them matches takes
	// policy.Default.
	Rules policy.Rules
	// Models are the aliases an answer may call, the preferred first. A session's settings name
	// the one its answers call. With none, a message is refused with ErrNoModel.
	Models []Model
	// Media are the capability models, which are handed the images and clips an answer's model
	// doesn't take. One left zero covers nothing.
	Media media.Models
	// Logger records each answer's failure; nil records none.
	Logger *slog.Logger
	// Events is how many recent events the stream keeps for a read to resume from; zero keeps 4096.
	Events int
	// EventBytes is how many bytes the documents of the events the stream keeps may take together;
	// zero allows 64 MiB. The stream drops its oldest events past either bound, but always keeps
	// the newest, however large.
	EventBytes int

	sessions session.Sessions
	feed     *feed
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu       sync.Mutex
	running  map[string]*answer
	failures map[string]string
	unsent   map[string][]Unsent
	stopped  map[string]*answer
	saving   map[string]chan struct{}
	settings map[string]Settings

	skillOffer *skillOffer
	listing    bool
	bare       map[string]bool

	updating sync.Map
	pages    chan struct{}

	treeMu sync.Mutex
	trees  map[string]*entries
}

// Start opens the settings' directory in Dir, making what is missing with
// mode 0700, its files 0600. It panics when Streams is nil, Dir is empty,
// or Program and ScratchDir both are.
func (s *Service) Start(context.Context) error {
	if s.Streams == nil {
		panic("chat: Service.Start requires Streams")
	}
	if s.Dir == "" {
		panic("chat: Service.Start requires a Dir")
	}
	if s.Program == "" && s.ScratchDir == "" {
		panic("chat: Service.Start requires a Program or a ScratchDir")
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, settingsDir), settingsMode); err != nil {
		return fmt.Errorf("chat: making the settings' directory: %w", err)
	}
	s.sessions = session.Sessions{Streams: s.Streams, Program: s.Program, ScratchDir: s.ScratchDir}
	s.feed = newFeed(cmp.Or(s.Events, defaultEvents), cmp.Or(s.EventBytes, defaultEventBytes))
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.running = map[string]*answer{}
	s.failures = map[string]string{}
	s.unsent = map[string][]Unsent{}
	s.stopped = map[string]*answer{}
	s.saving = map[string]chan struct{}{}
	s.settings = map[string]Settings{}
	s.trees = map[string]*entries{}
	s.bare = map[string]bool{}
	s.pages = make(chan struct{}, pagesAtOnce)
	return nil
}

// Shutdown cancels every answer that runs, and the listing of the skills
// that a [Usage] waits on, and waits for each to end, an answer once its end
// is stored, and for every save of an edit or a copy. When ctx ends first, it
// returns ctx's error.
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
	return nil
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
// far comes again. It reads no image's, clip's, or artifact's bytes. A session
// the store doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Read(ctx context.Context, id string) (Thread, error) {
	cursor := s.snapshot()
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return Thread{}, err
	}
	branch := sess.Branch()
	return Thread{Session: s.summary(sess), Items: s.threadItems(id, branch, branch), Cursor: cursor}, nil
}

// Unsent returns the messages left unsent in the session with id, whole,
// in the order its [Summary] counts them, each with the reason when its skill
// can't be loaded. A session with none returns none. A session the store
// doesn't hold is an error matching store.ErrNotFound. It reads none of the
// session's entries.
func (s *Service) Unsent(ctx context.Context, id string) ([]Unsent, error) {
	s.mu.Lock()
	ms := slices.Clone(s.unsent[id])
	s.mu.Unlock()
	if len(ms) > 0 {
		return ms, nil
	}
	if _, err := s.sessions.Origin(ctx, id); err != nil {
		return nil, err
	}
	return nil, nil
}

// Create starts a session with no entries.
func (s *Service) Create(ctx context.Context) (Summary, error) {
	sess, err := s.sessions.Create(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("chat: creating a session: %w", err)
	}
	return s.update(sess), nil
}

// Send starts an answer to m in the session with id, on the session's
// settings, and returns the session as it runs. The message is stored once
// the skills are listed and its own skill is loaded, in one append with the
// load, and one stopped before then is the session's Unsent. So is one whose
// skill can't be loaded, with the reason: nothing of it is stored, the other
// messages and a running answer go on without it, and with no message left no
// answer starts. A message with a skill and no words is stored as "/" and the
// skill's full name. While the session's answer runs, the message waits
// instead, and joins that answer ahead of its next model call, or starts the
// next answer when that one ends with no other call. The answer runs on once
// Send returns, whatever becomes of ctx. A message with neither text nor a
// skill is refused with ErrEmpty, one with more than one skill, or with a
// name no skill can have, with ErrSkills, one whose text is larger than 64
// KiB with ErrTooLong, and one with more than four images and clips, or with
// one that isn't as [Message] has it, with ErrMedia. A session whose answer
// waits or is unfinished refuses the message, and so does a lab with no
// alias. A running answer holds at most four messages that wait to join it,
// those handed to its next model call and not yet stored included, and
// refuses another with ErrQueueFull.
func (s *Service) Send(ctx context.Context, id string, m Message) (Summary, error) {
	if err := checkMessage(m); err != nil {
		return Summary{}, err
	}
	if len(s.Models) == 0 {
		return Summary{}, ErrNoModel
	}
	return s.start(ctx, id, &m, func(sess *session.Session) ([]Message, error) {
		if sess.Unfinished() {
			return nil, ErrUnfinished
		}
		return []Message{m}, nil
	})
}

// Continue continues the session with id, whose answer a crash cut off,
// with no new input, on the session's settings, and returns the session as
// it runs. A session that isn't unfinished refuses it with ErrFinished.
func (s *Service) Continue(ctx context.Context, id string) (Summary, error) {
	if len(s.Models) == 0 {
		return Summary{}, ErrNoModel
	}
	return s.start(ctx, id, nil, func(sess *session.Session) ([]Message, error) {
		if !sess.Unfinished() {
			return nil, ErrFinished
		}
		return nil, nil
	})
}

// Stop cancels the answer that runs in the session with id, through the
// answer's own context, and returns the session. The reply it cuts off is
// incomplete, as one Shutdown cuts off is, and the messages that waited to
// join it are the session's Unsent, as is its own when it wasn't stored
// yet. A session with no answer running is returned as it is.
func (s *Service) Stop(ctx context.Context, id string) (Summary, error) {
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return Summary{}, err
	}
	s.mu.Lock()
	if a := s.running[id]; a != nil {
		a.cancel()
	}
	s.mu.Unlock()
	return s.summary(sess), nil
}

// Decide resumes the answer of the session with id, which stopped at calls
// waiting on a person, with ds, one decision on each of those calls, and
// returns the session as it runs. It stores the rule of each call approved
// for good in the session's scope first. The answer runs on the session's
// settings. A session whose answer runs refuses the
// decisions with ErrRunning, and one that waits on none with ErrNotWaiting.
// Decisions that name a call that doesn't wait, decide one twice, or leave
// one undecided, an Always on a denial or on a call that can't be approved
// for good, and a Note on an approval are refused with ErrDecisions.
func (s *Service) Decide(ctx context.Context, id string, ds []Decision) (Summary, error) {
	if len(s.Models) == 0 {
		return Summary{}, ErrNoModel
	}
	a, _, err := s.reserve(ctx, id, nil)
	if err != nil {
		return Summary{}, err
	}
	sess, err := s.sessions.Open(ctx, id)
	var decisions []agent.Decision
	var always []policy.Rule
	if err == nil {
		decisions, always, err = decided(sess.Waiting(), ds)
	}
	for _, rule := range always {
		if err != nil {
			break
		}
		if _, err = s.rules(id).Add(ctx, sessionScope+id, rule); err != nil {
			err = fmt.Errorf("chat: storing a rule: %w", err)
		}
	}
	if err != nil {
		s.release(id, a)
		return Summary{}, err
	}
	s.mu.Lock()
	a.decisions = decisions
	if stopped := s.stopped[id]; stopped != nil {
		a.ended = stopped.ended
	}
	delete(s.stopped, id)
	s.mu.Unlock()
	sum := s.update(sess)
	go s.run(sess, a, a.ended)
	return sum, nil
}

func decided(w session.Stop, ds []Decision) ([]agent.Decision, []policy.Rule, error) {
	if len(w.Pending)+len(w.Suspended) == 0 {
		return nil, nil, ErrNotWaiting
	}
	rules := map[string]*policy.Rule{}
	for _, p := range w.Pending {
		rules[p.Entry] = p.Always
	}
	for _, p := range w.Suspended {
		rules[p.Entry] = nil
	}
	seen := map[string]bool{}
	var out []agent.Decision
	var always []policy.Rule
	for _, d := range ds {
		rule, waits := rules[d.Entry]
		switch {
		case !waits:
			return nil, nil, fmt.Errorf("%w: no call waits at entry %q", ErrDecisions, d.Entry)
		case seen[d.Entry]:
			return nil, nil, fmt.Errorf("%w: the call at entry %q is decided twice", ErrDecisions, d.Entry)
		case d.Always && !d.Approve:
			return nil, nil, fmt.Errorf("%w: the call at entry %q is denied for good; only an approval is", ErrDecisions, d.Entry)
		case d.Always && rule == nil:
			return nil, nil, fmt.Errorf("%w: the call at entry %q can't be approved for good", ErrDecisions, d.Entry)
		case d.Approve && d.Note != "":
			return nil, nil, fmt.Errorf("%w: the call at entry %q is approved with a note; only a denial carries one", ErrDecisions, d.Entry)
		}
		seen[d.Entry] = true
		out = append(out, agent.Decision{Entry: d.Entry, Approve: d.Approve, Note: d.Note})
		if d.Always {
			always = append(always, *rule)
		}
	}
	if len(seen) != len(rules) {
		return nil, nil, fmt.Errorf("%w: %d of the %d waiting calls are decided", ErrDecisions, len(seen), len(rules))
	}
	return out, always, nil
}

func (s *Service) rules(id string) policy.StoredRules {
	return policy.StoredRules{Streams: s.Streams, Scopes: []string{sessionScope + id, labScope}}
}

func (s *Service) policy(id string) policy.Policy {
	stored := s.rules(id)
	return policy.Func(func(ctx context.Context, call policy.Call) (policy.Effect, error) {
		for _, scope := range stored.Scopes {
			rules, err := stored.InForce(ctx, scope)
			if err != nil {
				return "", err
			}
			for _, r := range rules {
				if r.Matches(call) {
					return stored.Decide(ctx, call)
				}
			}
		}
		return s.Rules.Decide(ctx, call)
	})
}

// Aliases returns the model aliases a session's settings may name, the
// preferred first.
func (s *Service) Aliases() []Alias {
	out := make([]Alias, 0, len(s.Models))
	for _, m := range s.Models {
		out = append(out, Alias{
			Name: m.Name, Images: m.Images, Audio: m.Audio,
			ImagesCovered: s.describes(), AudioCovered: s.Media.Audio != media.Model{},
		})
	}
	return out
}

func (s *Service) describes() bool { return s.Media.Vision != media.Model{} }

func (s *Service) alias(name string) (Model, error) {
	if len(s.Models) == 0 {
		return Model{}, ErrNoModel
	}
	for _, m := range s.Models {
		if m.Name == name && name != "" {
			return m, nil
		}
	}
	return Model{}, ErrUnknownModel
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

func (s *Service) start(ctx context.Context, id string, queue *Message, ready func(*session.Session) ([]Message, error)) (Summary, error) {
	a, queued, err := s.reserve(ctx, id, queue)
	if err != nil {
		return Summary{}, err
	}
	if queued {
		return s.updateStored(id)
	}
	sess, err := s.sessions.Open(ctx, id)
	if err == nil && hasWaiting(sess) {
		err = ErrWaiting
	}
	var ms []Message
	if err == nil {
		ms, err = ready(sess)
	}
	if err != nil {
		s.release(id, a)
		return Summary{}, err
	}
	if len(ms) > 0 {
		s.mu.Lock()
		a.handed, a.starting, a.mark = ms, true, len(sess.Branch())
		delete(s.unsent, id)
		s.mu.Unlock()
	}
	sum := s.update(sess)
	go s.run(sess, a, nil)
	return sum, nil
}

func (s *Service) reserve(ctx context.Context, id string, queue *Message) (*answer, bool, error) {
	if err := s.lockUnsaving(ctx, id); err != nil {
		return nil, false, err
	}
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, false, ErrStopped
	}
	if a := s.running[id]; a != nil {
		if queue == nil {
			return nil, false, ErrRunning
		}
		if len(a.waiting()) >= maxWaiting {
			return nil, false, ErrQueueFull
		}
		a.queue = append(a.queue, *queue)
		return a, true, nil
	}
	a := s.answer(id)
	s.running[id] = a
	delete(s.failures, id)
	return a, false, nil
}

func (s *Service) answer(id string) *answer {
	set := s.settingsOf(id)
	model, _ := s.alias(set.Model)
	a := &answer{model: model, network: set.Network}
	a.ctx, a.cancel = context.WithCancel(context.WithValue(s.ctx, sessionKey{}, id))
	s.wg.Add(1)
	return a
}

func (s *Service) release(id string, a *answer) {
	s.mu.Lock()
	delete(s.running, id)
	s.leaveUnsent(id, a.queue)
	s.mu.Unlock()
	a.cancel()
	s.wg.Done()
}

func (a *answer) waiting() []Message {
	if a.starting && !slices.ContainsFunc(a.handed, func(m Message) bool { return len(m.Skills) > 0 }) {
		return a.queue
	}
	return slices.Concat(a.handed, a.queue)
}

func (s *Service) leaveUnsent(id string, ms []Message) {
	for _, m := range ms {
		s.unsent[id] = append(s.unsent[id], Unsent{Message: m})
	}
}

func hasWaiting(sess *session.Session) bool {
	w := sess.Waiting()
	return len(w.Pending)+len(w.Suspended) > 0
}

func (s *Service) lockUpdates(id string) (unlock func()) {
	held, _ := s.updating.LoadOrStore(id, &sync.Mutex{})
	mu := held.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (s *Service) update(sess *session.Session) Summary {
	defer s.lockUpdates(sess.ID())()
	return s.publishSummary(sess)
}

func (s *Service) updateStored(id string) (Summary, error) {
	defer s.lockUpdates(id)()
	sess, err := s.sessions.Open(context.Background(), id)
	if err != nil {
		return Summary{}, err
	}
	return s.publishSummary(sess), nil
}

func (s *Service) publishSummary(sess *session.Session) Summary {
	sum := s.summary(sess)
	s.feed.publish(TypeUpdated, sess.ID(), sum)
	return sum
}

func (s *Service) summary(sess *session.Session) Summary {
	id := sess.ID()
	branch := sess.Branch()
	sum := Summary{ID: id, Title: title(sess.Items()), Activity: created(id), State: Done, Artifacts: countArtifacts(branch)}
	if last, ok := sess.Last(); ok {
		sum.Activity, sum.Last = last.Time, last.ID
	}
	if bs, err := s.branches(context.Background(), sess); err == nil {
		sum.Branches = len(bs)
	} else if s.Logger != nil {
		s.Logger.Warn("chat: a session's branches can't be read", "session", id, "error", err)
	}
	sum.Origin = s.origin(context.Background(), id)
	w := sess.Waiting()
	sum.Waiting = len(w.Pending) + len(w.Suspended)
	if sum.Waiting > 0 {
		sum.Pending = pending(w)
	}
	s.mu.Lock()
	a := s.running[id]
	sum.Settings = s.settingsOf(id)
	if a != nil {
		sum.State, sum.Retrying = Running, a.retrying
		if a.handoff != (media.Handoff{}) {
			sum.Handoff = &Handoff{Images: a.handoff.Images, Clips: a.handoff.Clips}
		}
		for _, m := range a.waiting() {
			sum.Queued = append(sum.Queued, counted(m, ""))
		}
	}
	sum.Failure = s.failures[id]
	for _, u := range s.unsent[id] {
		sum.Unsent = append(sum.Unsent, counted(u.Message, u.Reason))
	}
	s.mu.Unlock()
	sum.Usage = s.usage(context.Background(), sess, branch, sum.Settings)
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

func counted(m Message, reason string) Queued {
	return Queued{Text: m.Text, Images: len(m.Images), Clips: len(m.Clips), Skills: m.Skills, Reason: reason}
}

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

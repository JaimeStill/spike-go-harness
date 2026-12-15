package chat

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

// Branch is one branch of a session, as the branch list shows it.
type Branch struct {
	// Last is the ID of the branch's last entry, which a [Move] names.
	Last string `json:"last"`
	// Entry is the ID of the branch's diverging message: the first person message after the last
	// entry on its path that more than one entry follows, or its first person message when no
	// entry on its path is followed by more than one. Empty when the path holds no person message.
	Entry string `json:"entry"`
	// Text is the diverging message's text.
	Text string `json:"text"`
	// Messages counts the person's and the model's messages on the branch's path.
	Messages int `json:"messages"`
	// Time is when the branch's last entry was appended.
	Time time.Time `json:"time"`
	// Current is true for the session's current branch.
	Current bool `json:"current"`
}

// Move is the body a session is moved with: the last entry of the branch it moves to.
type Move struct {
	Entry string `json:"entry"`
}

// Edit is the body a person's message is edited with: the message's entry, on the session's
// current branch, and the text and the skills sent in place of its own, as [Message] has them.
// The message's images and clips are sent again.
type Edit struct {
	Entry  string   `json:"entry"`
	Text   string   `json:"text"`
	Skills []string `json:"skills,omitempty"`
}

type entries struct {
	at       store.Position
	byID     map[string]node
	children map[string]int
	replied  bool
	used     compact.Totals
	figures  *figures
}

type node struct {
	id     string
	at     store.Position
	parent string
	time   time.Time
	spoken bool
	person bool
	text   string
}

func nodeOf(e session.Entry) node {
	text, person := personText(e)
	return node{id: e.ID, at: e.Position, parent: e.Parent, time: e.Time, spoken: spoken(e), person: person, text: text}
}

// Branches returns the branches of the session with id, the most recent activity first: each
// leaf of its tree of entries, and its current branch's end when that isn't one. A session the
// store doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Branches(ctx context.Context, id string) ([]Branch, error) {
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.branches(ctx, sess)
}

// Move moves the session with id to the end of another branch, which m names by its last entry,
// publishes the session's summary, and returns it. An entry that ends no branch is refused with
// ErrNotBranch. A session whose answer runs refuses the move with ErrRunning, one whose answer
// waits on a person's decisions with ErrWaiting, and one whose answer a crash cut off with
// ErrUnfinished.
func (s *Service) Move(ctx context.Context, id string, m Move) (Summary, error) {
	if m.Entry == "" {
		return Summary{}, ErrNotBranch
	}
	s.mu.Lock()
	sess, err := s.moveTo(ctx, id, m.Entry)
	s.mu.Unlock()
	if err != nil {
		return Summary{}, err
	}
	sum := s.summary(sess)
	s.feed.publish(TypeUpdated, id, sum)
	return sum, nil
}

func (s *Service) moveTo(ctx context.Context, id, entry string) (*session.Session, error) {
	switch {
	case s.ctx.Err() != nil:
		return nil, ErrStopped
	case s.running[id] != nil:
		return nil, ErrRunning
	case s.stopped[id] != nil:
		return nil, ErrWaiting
	}
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := idle(sess); err != nil {
		return nil, err
	}
	bs, err := s.branches(ctx, sess)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(bs, func(b Branch) bool { return b.Last == entry }) {
		return nil, ErrNotBranch
	}
	if err := sess.Move(ctx, entry); err != nil {
		return nil, err
	}
	return sess, nil
}

// Edit sends e's text and skills in place of those of the person's message e names, with the
// message's images and clips as they are, on the session's settings, and returns the session as
// it runs: it moves the session to where the message's answer began and starts an answer there,
// as Send does, so the message stays on its own branch. A skill is loaded as it is now. When it
// can't be, the edited message is the session's Unsent, as Send has it, and the session stays
// where it moved, so a message sent next takes the edit's place. An entry that isn't a person's
// message on the current branch is refused with ErrNotMessage, an edit with neither text nor a
// skill with ErrEmpty, skills that Send refuses with ErrSkills, and a message with an image or a
// clip whose file is missing with ErrCantEdit, which leaves the session where it was. A session
// whose answer runs, waits, or is unfinished refuses the edit, as does a lab with no alias.
func (s *Service) Edit(ctx context.Context, id string, e Edit) (Summary, error) {
	if e.Entry == "" {
		return Summary{}, ErrNotMessage
	}
	if err := checkWords(e.Text, e.Skills); err != nil {
		return Summary{}, err
	}
	if len(s.Models) == 0 {
		return Summary{}, ErrNoModel
	}
	return s.start(ctx, id, nil, func(sess *session.Session) ([]Message, error) {
		if sess.Unfinished() {
			return nil, ErrUnfinished
		}
		branch := sess.Branch()
		before, at, err := editPoint(branch, e.Entry)
		if err != nil {
			return nil, err
		}
		stored, err := wholeMessage(ctx, sess, branch[at])
		if err != nil {
			return nil, err
		}
		if err := sess.Move(ctx, before); err != nil {
			return nil, err
		}
		if pins := pinsBefore(branch[at:]); len(pins) > 0 {
			if _, err := sess.Append(ctx, pins...); err != nil {
				return nil, fmt.Errorf("chat: keeping the loaded skills: %w", err)
			}
		}
		m := sentMessage(stored)
		m.Text, m.Skills = e.Text, e.Skills
		return []Message{m}, nil
	})
}

func idle(sess *session.Session) error {
	switch {
	case hasWaiting(sess):
		return ErrWaiting
	case sess.Unfinished():
		return ErrUnfinished
	}
	return nil
}

func editPoint(branch []session.Entry, entry string) (before string, at int, err error) {
	at = slices.IndexFunc(branch, func(e session.Entry) bool { return e.ID == entry })
	if at < 0 || !personMessage(branch[at]) {
		return "", 0, ErrNotMessage
	}
	before = branch[at].Parent
	if at > 0 {
		if _, begun := branch[at-1].Data.(session.Begin); begun {
			before = branch[at-1].Parent
		}
	}
	return before, at, nil
}

func personMessage(e session.Entry) bool {
	_, ok := personText(e)
	return ok
}

func asPersonMessage(e session.Entry) (protocol.Message, bool) {
	it, ok := e.Data.(session.Item)
	if !ok {
		return protocol.Message{}, false
	}
	m, ok := it.Item.(protocol.Message)
	return m, ok && m.Role == protocol.RoleUser
}

func personText(e session.Entry) (string, bool) {
	m, ok := asPersonMessage(e)
	if !ok {
		return "", false
	}
	var b strings.Builder
	for _, p := range m.Content {
		if t, ok := p.(protocol.InputText); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String(), true
}

func spoken(e session.Entry) bool {
	it, ok := e.Data.(session.Item)
	if !ok {
		return false
	}
	m, ok := it.Item.(protocol.Message)
	return ok && (m.Role == protocol.RoleUser || m.Role == protocol.RoleAssistant)
}

func (s *Service) branches(ctx context.Context, sess *session.Session) ([]Branch, error) {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	t, err := s.refresh(ctx, sess.ID())
	if err != nil {
		return nil, err
	}
	current, hasCurrent := sess.Last()
	out := []Branch{}
	for _, n := range t.byID {
		leaf := t.children[n.id] == 0
		if !leaf && (!hasCurrent || n.id != current.ID) {
			continue
		}
		b := t.branch(n)
		b.Current = hasCurrent && n.id == current.ID
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b Branch) int {
		return cmp.Or(b.Time.Compare(a.Time), strings.Compare(b.Last, a.Last))
	})
	return out, nil
}

func (s *Service) entry(ctx context.Context, id, entry string) (node, bool, error) {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	t, err := s.refresh(ctx, id)
	if err != nil {
		return node{}, false, err
	}
	n, ok := t.byID[entry]
	return n, ok, nil
}

func (s *Service) refresh(ctx context.Context, id string) (*entries, error) {
	t := s.trees[id]
	if t == nil {
		t = &entries{byID: map[string]node{}, children: map[string]int{}, used: compact.Totals{}}
	}
	for e, err := range s.sessions.Read(ctx, id, t.at) {
		if err != nil {
			return nil, fmt.Errorf("chat: reading the session's entries: %w", err)
		}
		t.byID[e.ID] = nodeOf(e)
		t.children[e.Parent]++
		if _, ok := e.Data.(session.Response); ok {
			t.replied = true
		}
		t.used.Add(e)
		t.at = e.Position
	}
	s.trees[id] = t
	return t, nil
}

func (t *entries) branch(last node) Branch {
	var path []node
	for n, ok := last, true; ok; n, ok = t.byID[n.parent] {
		path = append(path, n)
		if n.parent == "" {
			break
		}
	}
	slices.Reverse(path)
	b := Branch{Last: last.id, Time: last.time}
	diverged := t.children[""] > 1
	var first, after *node
	for i, n := range path {
		if n.spoken {
			b.Messages++
		}
		if n.person {
			if first == nil {
				first = &path[i]
			}
			if diverged {
				after, diverged = &path[i], false
			}
		}
		if i < len(path)-1 && t.children[n.id] > 1 {
			diverged, after = true, nil
		}
	}
	if after == nil {
		after = first
	}
	if after != nil {
		b.Entry, b.Text = after.id, after.text
	}
	return b
}

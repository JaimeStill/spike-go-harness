package chat

import (
	"context"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/session"
)

// The types of the stream's events. Each event's subject is its session's id.
const (
	// TypeUpdated is a session created or changed; its data is the session's [Summary].
	TypeUpdated = "lab.session.updated"
	// TypeStreamed is text a reply streamed, provisional until the [Appended] that commits the
	// reply; its data is a [Delta].
	TypeStreamed = "lab.reply.streamed"
	// TypeDiscarded is a reply whose streamed text is dropped, as a broken reply that is sent
	// again, or one that failed, is; its data is a [Reply].
	TypeDiscarded = "lab.reply.discarded"
	// TypeIncomplete is a reply that cancelling its answer cut off, whose streamed text stays as
	// it is, never committed; its data is a [Reply].
	TypeIncomplete = "lab.reply.incomplete"
	// TypeAppended is what an answer stored in its session; its data is an [Appended].
	TypeAppended = "lab.items.appended"
)

// The kinds of a [Delta]'s text.
const (
	KindText      = "text"
	KindReasoning = "reasoning"
	KindRefusal   = "refusal"
)

const (
	maxCalls        = 8
	maxRepeats      = 2
	maxOutputTokens = 4096
)

// Delta is text a reply streamed: its model call's place in its answer,
// the item's place in the reply's output, the kind of the text, and the
// text appended.
type Delta struct {
	Call  int    `json:"call"`
	Index int    `json:"index"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
}

// Reply names one model call of an answer, by its place from 1.
type Reply struct {
	Call int `json:"call"`
}

// Appended is the thread items one append stored, and the model call
// whose reply it commits, 0 when it commits none.
type Appended struct {
	Items     []Item `json:"items"`
	Committed int    `json:"committed,omitzero"`
}

// run answers sess with input, or resumes it with the answer's decisions,
// under the answer's context, publishing each event the page shows.
func (s *Service) run(sess *session.Session, a *answer, input []protocol.Item) {
	defer s.wg.Done()
	tools := s.Tools
	if a.network {
		tools = s.NetworkTools
	}
	ag := agent.Agent{
		Client:          a.model.Client,
		Model:           a.model.Name,
		Trusted:         tools,
		Policy:          s.policy(sess.ID()),
		MaxCalls:        maxCalls,
		MaxRepeats:      maxRepeats,
		MaxOutputTokens: maxOutputTokens,
	}
	in := agent.Answer{Session: sess, Input: input, Before: s.before(sess, a)}
	events := ag.Run(a.ctx, in)
	if a.decisions != nil {
		events = ag.Resume(a.ctx, in, a.decisions)
	}
	var failed error
	for ev, err := range events {
		if err != nil {
			failed = err
			continue
		}
		s.observe(sess, a, ev)
	}
	s.finish(sess, a, failed)
}

// before returns the answer's Before: it hands the messages queued since
// the last model call to the next, marking where the session's branch
// stood, so finish can tell whether they were stored.
func (s *Service) before(sess *session.Session, a *answer) func(context.Context, int) ([]protocol.Item, error) {
	return func(context.Context, int) ([]protocol.Item, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(a.queue) == 0 || a.ctx.Err() != nil {
			return nil, nil
		}
		a.handed, a.queue = append(a.handed, a.queue...), nil
		a.mark = len(sess.Branch())
		items := make([]protocol.Item, 0, len(a.handed))
		for _, h := range a.handed {
			items = append(items, userMessage(h.text))
		}
		return items, nil
	}
}

func (s *Service) observe(sess *session.Session, a *answer, ev agent.Event) {
	id := sess.ID()
	switch e := ev.(type) {
	case agent.ModelEvent:
		d, ok := delta(e)
		if !ok {
			return
		}
		s.mu.Lock()
		if !a.replying {
			a.replying, a.call, a.from = true, e.Call, s.feed.latest()
		}
		retried := a.retrying
		a.retrying = false
		s.mu.Unlock()
		if retried {
			s.feed.publish(TypeUpdated, id, s.summary(sess))
		}
		s.feed.publish(TypeStreamed, id, d)
	case agent.Repeat:
		s.mu.Lock()
		a.replying, a.retrying = false, true
		s.mu.Unlock()
		s.feed.publish(TypeDiscarded, id, Reply{Call: e.Call})
		s.feed.publish(TypeUpdated, id, s.summary(sess))
	case agent.Appended:
		s.mu.Lock()
		a.handed = nil
		s.mu.Unlock()
		committed := 0
		for _, entry := range e.Entries {
			if r, ok := entry.Data.(session.Response); ok {
				committed = r.Call
			}
		}
		if committed != 0 {
			s.mu.Lock()
			a.replying = false
			s.mu.Unlock()
		}
		s.feed.publish(TypeAppended, id, Appended{Items: threadItems(e.Entries, sess.Branch()), Committed: committed})
		s.feed.publish(TypeUpdated, id, s.summary(sess))
	case agent.AnswerEnd:
		s.mu.Lock()
		a.ended = e.Result.Ended
		s.mu.Unlock()
	}
}

// finish ends the answer: a reply still streaming is incomplete when the
// answer was cancelled and discarded otherwise, and a failure is kept for
// the session's summary. The messages that waited and were never stored
// start the next answer, unless the answer was cancelled or failed, or the
// session can't take a message; then they are the session's Unsent. An
// answer that leaves calls waiting is kept for Decide to resume.
func (s *Service) finish(sess *session.Session, a *answer, failed error) {
	id := sess.ID()
	s.mu.Lock()
	cancelled := a.ctx.Err() != nil
	a.cancel()
	if len(a.handed) > 0 && storedSince(sess, a.mark) {
		a.handed = nil
	}
	waited := append(a.handed, a.queue...)
	a.handed, a.queue = nil, nil
	if failed != nil && !cancelled {
		s.failures[id] = failed.Error()
	}
	var next *answer
	switch {
	case len(waited) == 0:
	case cancelled || failed != nil || hasWaiting(sess) || sess.Unfinished():
		if s.ctx.Err() == nil {
			s.unsent[id] = texts(waited)
		}
	default:
		next = s.answer(waited[0])
	}
	if next != nil {
		s.running[id] = next
	} else {
		delete(s.running, id)
	}
	if hasWaiting(sess) {
		s.stopped[id] = a
	}
	replying, call := a.replying, a.call
	s.mu.Unlock()
	if failed != nil && !cancelled && s.Logger != nil {
		s.Logger.Error("chat: an answer failed", "session", id, "model", a.model.Name, "error", failed)
	}
	if replying {
		typ := TypeDiscarded
		if cancelled {
			typ = TypeIncomplete
		}
		s.feed.publish(typ, id, Reply{Call: call})
	}
	s.feed.publish(TypeUpdated, id, s.summary(sess))
	if next != nil {
		input := make([]protocol.Item, 0, len(waited))
		for _, h := range waited {
			input = append(input, userMessage(h.text))
		}
		go s.run(sess, next, input)
	}
}

// storedSince reports whether the session's branch holds a person's
// message after its first mark entries.
func storedSince(sess *session.Session, mark int) bool {
	branch := sess.Branch()
	if len(branch) <= mark {
		return false
	}
	for _, e := range branch[mark:] {
		if it, ok := e.Data.(session.Item); ok {
			if m, ok := it.Item.(protocol.Message); ok && m.Role == protocol.RoleUser {
				return true
			}
		}
	}
	return false
}

func delta(e agent.ModelEvent) (Delta, bool) {
	switch ev := e.Event.(type) {
	case protocol.OutputTextDelta:
		return Delta{Call: e.Call, Index: ev.OutputIndex, Kind: KindText, Text: ev.Delta}, true
	case protocol.ReasoningDelta:
		return Delta{Call: e.Call, Index: ev.OutputIndex, Kind: KindReasoning, Text: ev.Delta}, true
	case protocol.RefusalDelta:
		return Delta{Call: e.Call, Index: ev.OutputIndex, Kind: KindRefusal, Text: ev.Delta}, true
	}
	return Delta{}, false
}

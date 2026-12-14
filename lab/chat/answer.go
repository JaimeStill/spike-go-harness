package chat

import (
	"context"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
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
	// TypeDeleted is a session deleted; its data is an object whose id is the session's id.
	TypeDeleted = "lab.session.deleted"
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

func (s *Service) run(sess *session.Session, a *answer, input []protocol.Item) {
	defer s.wg.Done()
	tools := s.Tools
	if a.network {
		tools = s.NetworkTools
	}
	if a.model.Images || s.describes() {
		tools = slices.Concat(tools, s.ImageTools)
	}
	handoff, about := s.Media.Answer(sess, media.Options{
		Images: a.model.Images, Audio: a.model.Audio, OnHandoff: s.handingOff(sess, a),
	})
	tools = slices.Concat(tools, []tool.Source{about})
	ag := agent.Agent{
		Client:          a.model.Client,
		Model:           a.model.Name,
		Images:          a.model.Images,
		Audio:           a.model.Audio,
		Trusted:         tools,
		Policy:          s.policy(sess.ID()),
		MaxCalls:        maxCalls,
		MaxRepeats:      maxRepeats,
		MaxOutputTokens: maxOutputTokens,
		Hooks:           []hook.Hooks{{BeforeModel: s.queued(sess, a)}, handoff},
	}
	in := agent.Answer{Session: sess, Input: input}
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

func (s *Service) queued(sess *session.Session, a *answer) func(context.Context, int, *protocol.Request) ([]protocol.Item, error) {
	return func(context.Context, int, *protocol.Request) ([]protocol.Item, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(a.queue) == 0 || a.ctx.Err() != nil {
			return nil, nil
		}
		a.handed, a.queue = append(a.handed, a.queue...), nil
		a.mark = len(sess.Branch())
		return userMessages(a.handed), nil
	}
}

func (s *Service) handingOff(sess *session.Session, a *answer) func(media.Handoff) {
	return func(h media.Handoff) {
		s.mu.Lock()
		a.handoff = h
		s.mu.Unlock()
		s.feed.publish(TypeUpdated, sess.ID(), s.summary(sess))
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
		if slices.ContainsFunc(e.Entries, personMessage) {
			s.mu.Lock()
			a.handed = nil
			s.mu.Unlock()
		}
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
		if err := loadMedia(context.WithoutCancel(a.ctx), sess, e.Entries); err != nil && s.Logger != nil {
			s.Logger.Error("chat: an event shows an image or a clip without its bytes", "session", id, "error", err)
		}
		s.feed.publish(TypeAppended, id, Appended{Items: threadItems(e.Entries, sess.Branch()), Committed: committed})
		s.feed.publish(TypeUpdated, id, s.summary(sess))
	case agent.AnswerEnd:
		s.mu.Lock()
		a.ended = e.Result.Ended
		s.mu.Unlock()
	}
}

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
			s.unsent[id] = waited
		}
	default:
		next = s.answer(id)
		next.handed, next.mark = waited, len(sess.Branch())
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
		go s.run(sess, next, userMessages(waited))
	}
}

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

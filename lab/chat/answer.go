package chat

import (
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

// run answers sess with input, under the Service's context, publishing
// each event the page shows.
func (s *Service) run(sess *session.Session, a *answer, input []protocol.Item) {
	defer s.wg.Done()
	ag := agent.Agent{
		Client:          a.model.Client,
		Model:           a.model.Name,
		MaxCalls:        maxCalls,
		MaxRepeats:      maxRepeats,
		MaxOutputTokens: maxOutputTokens,
	}
	var failed error
	for ev, err := range ag.Run(s.ctx, agent.Answer{Session: sess, Input: input}) {
		if err != nil {
			failed = err
			continue
		}
		s.observe(sess, a, ev)
	}
	s.finish(sess, a, failed)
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
		s.feed.publish(TypeAppended, id, Appended{Items: threadItems(e.Entries), Committed: committed})
		s.feed.publish(TypeUpdated, id, s.summary(sess))
	}
}

// finish ends the answer: a reply still streaming is incomplete when the
// answer was cancelled and discarded otherwise, and a failure is kept for
// the session's summary.
func (s *Service) finish(sess *session.Session, a *answer, failed error) {
	id := sess.ID()
	cancelled := s.ctx.Err() != nil
	s.mu.Lock()
	delete(s.running, id)
	if failed != nil && !cancelled {
		s.failures[id] = failed.Error()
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

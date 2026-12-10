package chat

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

// Fork is the body a session is forked with: the entry the fork's copied path ends at, a person's
// or the model's message stored on the session.
type Fork struct {
	Entry string `json:"entry"`
}

// Origin is where a forked session came from: the session it was forked from, which may since be
// deleted, and the entry it was forked at.
type Origin struct {
	Session string `json:"session"`
	Entry   string `json:"entry"`
}

type deleted struct {
	ID string `json:"id"`
}

// Fork copies the path of the session with id up to the entry f names into a new session, in any
// state of the source, and writes nothing to the source. The new session takes a copy of the
// source's settings and of every rule in force in the source's own scope. Fork publishes the new
// session's summary and returns it. An entry that isn't a person's or the model's message stored
// on the session is refused with ErrNotForkable. A session the store doesn't hold is an error
// matching store.ErrNotFound.
func (s *Service) Fork(ctx context.Context, id string, f Fork) (Summary, error) {
	if f.Entry == "" {
		return Summary{}, ErrNotForkable
	}
	src, err := s.sessions.Open(ctx, id)
	if err != nil {
		return Summary{}, err
	}
	e, ok, err := s.entry(ctx, id, f.Entry)
	if err != nil {
		return Summary{}, err
	}
	if !ok || !spoken(e) {
		return Summary{}, ErrNotForkable
	}
	forked, err := src.Fork(ctx, s.sessions, f.Entry)
	if err != nil {
		return Summary{}, err
	}
	if err := s.inherit(ctx, id, forked.ID()); err != nil {
		s.mu.Lock()
		if rerr := s.remove(ctx, forked.ID()); rerr != nil && s.Logger != nil {
			s.Logger.Warn("chat: a fork that failed can't be removed", "session", forked.ID(), "error", rerr)
		}
		s.mu.Unlock()
		return Summary{}, err
	}
	sum := s.summary(forked)
	s.feed.publish(TypeUpdated, forked.ID(), sum)
	return sum, nil
}

func (s *Service) inherit(ctx context.Context, from, to string) error {
	s.mu.Lock()
	err := s.writeSettings(to, s.settingsOf(from))
	s.mu.Unlock()
	if err != nil {
		return err
	}
	rules := policy.StoredRules{Streams: s.store.Streams(), Scopes: []string{sessionScope + from, sessionScope + to}}
	held, err := rules.InForce(ctx, sessionScope+from)
	if err != nil {
		return fmt.Errorf("chat: reading the session's rules: %w", err)
	}
	for _, r := range held {
		if _, err := rules.Add(ctx, sessionScope+to, r.Rule); err != nil {
			return fmt.Errorf("chat: copying a rule: %w", err)
		}
	}
	return nil
}

// Delete deletes the session with id, its children, and their scratch, but not its forks, with
// the session's rules and settings, forgets it, and publishes a [TypeDeleted] event. A session
// whose answer runs refuses it with ErrRunning; one that waits on decisions, or that a crash cut
// off, is deleted. A session the store doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	err := s.deleteIdle(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.feed.publish(TypeDeleted, id, deleted{ID: id})
	return nil
}

func (s *Service) deleteIdle(ctx context.Context, id string) error {
	switch {
	case s.ctx.Err() != nil:
		return ErrStopped
	case s.running[id] != nil:
		return ErrRunning
	}
	if _, err := s.sessions.Origin(ctx, id); errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidName) {
		return err
	}
	return s.remove(ctx, id)
}

func (s *Service) remove(ctx context.Context, id string) error {
	defer s.forget(id)
	if err := s.store.Streams().Delete(ctx, sessionScope+id); err != nil {
		return fmt.Errorf("chat: deleting the session's rules: %w", err)
	}
	if err := os.Remove(s.settingsPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("chat: deleting the session's settings: %w", err)
	}
	if err := s.sessions.Delete(ctx, id); err != nil {
		return fmt.Errorf("chat: deleting the session: %w", err)
	}
	return nil
}

func (s *Service) forget(id string) {
	delete(s.running, id)
	delete(s.failures, id)
	delete(s.unsent, id)
	delete(s.stopped, id)
	delete(s.settings, id)
	s.treeMu.Lock()
	delete(s.trees, id)
	s.treeMu.Unlock()
}

func (s *Service) origin(ctx context.Context, id string) *Origin {
	o, err := s.sessions.Origin(ctx, id)
	if err != nil {
		if s.Logger != nil {
			s.Logger.Warn("chat: a session's origin can't be read", "session", id, "error", err)
		}
		return nil
	}
	if f, ok := o.(session.Fork); ok {
		return &Origin{Session: f.Session, Entry: f.Entry}
	}
	return nil
}

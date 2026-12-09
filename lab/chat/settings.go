package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	settingsDir  = "settings"
	settingsMode = 0o700
)

// Settings is a session's settings: the model alias its answers call and
// whether they have the network. An answer takes them as they stand when it
// starts.
type Settings struct {
	Model   string `json:"model"`
	Network bool   `json:"network"`
}

// SetSettings stores set as the settings of the session with id, and
// returns the session. A model alias the lab isn't configured with is
// refused with ErrUnknownModel, or ErrNoModel when it has none. A session
// whose answer runs refuses them with ErrRunning, and one whose answer waits
// on a person's decisions with ErrWaiting.
func (s *Service) SetSettings(ctx context.Context, id string, set Settings) (Summary, error) {
	if _, err := s.alias(set.Model); err != nil {
		return Summary{}, err
	}
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return Summary{}, err
	}
	if hasWaiting(sess) {
		return Summary{}, ErrWaiting
	}
	s.mu.Lock()
	switch {
	case s.running[id] != nil:
		err = ErrRunning
	case s.stopped[id] != nil:
		err = ErrWaiting
	default:
		err = s.writeSettings(id, set)
	}
	s.mu.Unlock()
	if err != nil {
		return Summary{}, err
	}
	sum := s.summary(sess)
	s.feed.publish(TypeUpdated, id, sum)
	return sum, nil
}

func (s *Service) defaults() Settings {
	if len(s.Models) == 0 {
		return Settings{}
	}
	return Settings{Model: s.Models[0].Name}
}

func (s *Service) settingsPath(id string) string {
	return filepath.Join(s.Dir, settingsDir, id+".json")
}

func (s *Service) settingsOf(id string) Settings {
	if set, ok := s.settings[id]; ok {
		return set
	}
	set := s.defaults()
	b, err := os.ReadFile(s.settingsPath(id))
	if err == nil {
		err = json.Unmarshal(b, &set)
	}
	switch {
	case err == nil:
		if _, err := s.alias(set.Model); err != nil {
			set.Model = s.defaults().Model
		}
	case errors.Is(err, fs.ErrNotExist):
	default:
		set = s.defaults()
		if s.Logger != nil {
			s.Logger.Warn("chat: a session's settings can't be read; it takes the defaults", "session", id, "error", err)
		}
	}
	s.settings[id] = set
	return set
}

func (s *Service) writeSettings(id string, set Settings) error {
	b, err := json.Marshal(set)
	if err != nil {
		return fmt.Errorf("chat: encoding the settings: %w", err)
	}
	dir := filepath.Join(s.Dir, settingsDir)
	f, err := os.CreateTemp(dir, id+".*.tmp")
	if err != nil {
		return fmt.Errorf("chat: storing the settings: %w", err)
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), s.settingsPath(id))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("chat: storing the settings: %w", err)
	}
	s.settings[id] = set
	return nil
}

package chat

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	editLimit    = 500_000
	copyLimit    = 32 << 20
	checkFault   = "Something went wrong while the file was checked, so it wasn't saved."
	checkRefused = "The file's type refused it, and gave no reason."
)

// The types of a [SaveError], each the type of its problem.
const (
	// SaveBusyType is a save while the session's answer runs, waits on decisions, or is unfinished, or once a
	// failed answer left a call with no output.
	SaveBusyType = "urn:harness-lab:problem:save-busy"
	// SaveStaleType is an edit that didn't begin from the newest version of its name on the current branch.
	SaveStaleType = "urn:harness-lab:problem:save-stale"
	// SaveNotOnBranchType is an edit of a name the current branch has no artifact of, or a copy of a version that
	// isn't on it.
	SaveNotOnBranchType = "urn:harness-lab:problem:save-not-on-branch"
	// SaveNameTakenType is a copy to a name the current branch has an artifact of.
	SaveNameTakenType = "urn:harness-lab:problem:save-name-taken"
	// SaveNameType is a copy to a name no artifact can have.
	SaveNameType = "urn:harness-lab:problem:save-name"
	// SaveRefusedType is a file the Check of its type refused.
	SaveRefusedType = "urn:harness-lab:problem:save-refused"
	// SaveTooLargeType is an edit over 500 kB, or a copy of a version over 32 MiB.
	SaveTooLargeType = "urn:harness-lab:problem:save-too-large"
	// SaveNotTextType is an edit that isn't UTF-8 text.
	SaveNotTextType = "urn:harness-lab:problem:save-not-text"
	// SaveMissingType is a copy of a version whose bytes are missing.
	SaveMissingType = "urn:harness-lab:problem:save-missing"
	// SaveFaultType is a Check that panicked.
	SaveFaultType = "urn:harness-lab:problem:save-fault"
)

// SaveError is why a person's edit or copy wasn't saved. Nothing of it is stored.
type SaveError struct {
	// Type tells the refusals apart, one of the types such as [SaveStaleType].
	Type string
	// Reason says why in words for a person, on one line.
	Reason string
	// Newest is the newest version of the edit's name on the current branch, for [SaveStaleType] alone. To save
	// the edit all the same, save it again from this one.
	Newest *Artifact
}

func (e *SaveError) Error() string { return "chat: the artifact wasn't saved: " + e.Reason }

// Copy is the body a version of an artifact is copied with: the new artifact's name.
type Copy struct {
	Name string `json:"name"`
}

// Saved is the version a person's edit or copy made.
type Saved struct {
	// Version is the new version, as the artifact list shows it.
	Version Artifact `json:"version"`
	// Note is the advice of its type's Check on the file, saved all the same; empty for none.
	Note string `json:"note,omitzero"`
}

// SaveEdit saves data, a person's edit of the artifact at index of those the output that entry holds came with,
// as the next version of its name on the current branch of the session with id, as artifact.SaveEdit does. It
// publishes the items stored and the session's summary, and returns the new version. The bytes are kept exactly,
// and may be none.
//
// It fails with a [SaveError] when the edit is refused: for the session, which must have no answer running,
// waiting, or unfinished, for a version that isn't the newest of its name, for data that is over 500 kB or isn't
// UTF-8 text, and by the Check of its type. A Check that panics refuses it too, is logged to Logger with its
// stack, and its text isn't in the error. An entry the session doesn't hold, or an index of no artifact, is
// refused with ErrNoArtifact. A session the store doesn't hold is an error matching store.ErrNotFound.
//
// While a save of the session goes on, whatever would start an answer, move or delete the session, or save again
// waits until it ends or its own ctx does. So of two edits saved at once from one version, one is stored and the
// other is refused as stale, and a message sent meanwhile is answered with the new version. A save that has begun
// runs to its end, whatever becomes of ctx.
func (s *Service) SaveEdit(ctx context.Context, id, entry string, index int, data []byte) (Saved, error) {
	switch {
	case len(data) > editLimit:
		return Saved{}, &SaveError{Type: SaveTooLargeType, Reason: fmt.Sprintf("The text is too large to save: it is more than %d bytes (500 kB).", editLimit)}
	case !utf8.Valid(data):
		return Saved{}, &SaveError{Type: SaveNotTextType, Reason: "The text isn't valid UTF-8, so it can't be saved."}
	}
	from, err := s.version(ctx, id, entry, index)
	if err != nil {
		return Saved{}, err
	}
	return s.save(ctx, id, func(ctx context.Context, sess *session.Session) (artifact.Saved, error) {
		return artifact.SaveEdit(ctx, sess, s.Types, from, data)
	})
}

// SaveCopy saves the bytes of a version on the current branch of the session with id, which entry and index name
// as SaveEdit's do, as version 1 of the artifact that c names, as artifact.SaveCopy does. It is SaveEdit in all
// else, but that it takes a version of any type and of up to 32 MiB, and is refused for a name that is taken or
// isn't allowed, and for a version whose bytes are missing.
func (s *Service) SaveCopy(ctx context.Context, id, entry string, index int, c Copy) (Saved, error) {
	from, err := s.version(ctx, id, entry, index)
	if err != nil {
		return Saved{}, err
	}
	if from.Size > copyLimit {
		return Saved{}, &SaveError{Type: SaveTooLargeType, Reason: fmt.Sprintf("The version is too large to copy: it is %d bytes, more than %d (32 MiB).", from.Size, copyLimit)}
	}
	return s.save(ctx, id, func(ctx context.Context, sess *session.Session) (artifact.Saved, error) {
		return artifact.SaveCopy(ctx, sess, s.Types, from, c.Name)
	})
}

func (s *Service) version(ctx context.Context, id, entry string, index int) (session.ArtifactVersion, error) {
	_, a, err := s.artifactAt(ctx, id, entry, index)
	return session.ArtifactVersion{Entry: entry, Index: index, Name: a.Name, Type: a.Type, Size: a.Size}, err
}

func (s *Service) save(ctx context.Context, id string, write func(context.Context, *session.Session) (artifact.Saved, error)) (Saved, error) {
	release, err := s.hold(ctx, id)
	if errors.Is(err, ErrRunning) {
		return Saved{}, busy(err)
	}
	if err != nil {
		return Saved{}, err
	}
	defer release()
	sess, saved, err := s.written(ctx, id, write)
	if err != nil {
		return Saved{}, s.unsaved(id, sess, err)
	}
	defer s.lockUpdates(id)()
	s.feed.publish(TypeAppended, id, s.appended(id, saved.Entries, sess.Branch()))
	s.publishSummary(sess)
	return Saved{Version: s.artifactOf(id, saved.Version), Note: saved.Note}, nil
}

func (s *Service) hold(ctx context.Context, id string) (release func(), err error) {
	if err := s.lockUnsaving(ctx, id); err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	switch {
	case s.ctx.Err() != nil:
		return nil, ErrStopped
	case s.running[id] != nil:
		return nil, ErrRunning
	}
	ended := make(chan struct{})
	s.saving[id] = ended
	s.wg.Add(1)
	return func() {
		s.mu.Lock()
		delete(s.saving, id)
		s.mu.Unlock()
		close(ended)
		s.wg.Done()
	}, nil
}

func (s *Service) lockUnsaving(ctx context.Context, id string) error {
	for {
		s.mu.Lock()
		ended := s.saving[id]
		if ended == nil {
			return nil
		}
		s.mu.Unlock()
		select {
		case <-ended:
		case <-ctx.Done():
			return fmt.Errorf("chat: waiting for a save to end: %w", ctx.Err())
		}
	}
}

func (s *Service) written(ctx context.Context, id string, write func(context.Context, *session.Session) (artifact.Saved, error)) (*session.Session, artifact.Saved, error) {
	for {
		sess, err := s.sessions.Open(ctx, id)
		if err != nil {
			return nil, artifact.Saved{}, err
		}
		saved, err := s.recovered(id, func() (artifact.Saved, error) { return write(context.WithoutCancel(ctx), sess) })
		if !errors.Is(err, store.ErrConflict) || ctx.Err() != nil {
			return sess, saved, err
		}
	}
}

func (s *Service) recovered(id string, write func() (artifact.Saved, error)) (saved artifact.Saved, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			s.logPanic("chat: saving an artifact panicked", cause, "session", id)
			saved, err = artifact.Saved{}, &SaveError{Type: SaveFaultType, Reason: checkFault}
		}
	}()
	return write()
}

func (s *Service) unsaved(id string, sess *session.Session, err error) error {
	if stale, ok := errors.AsType[*artifact.StaleError](err); ok {
		newest := s.artifactOf(id, stale.Newest)
		return &SaveError{Type: SaveStaleType, Reason: fmt.Sprintf("The edit didn't begin from the newest version, which is version %d.", newest.Version), Newest: &newest}
	}
	switch {
	case errors.Is(err, artifact.ErrBusy):
		return busy(idle(sess))
	case errors.Is(err, artifact.ErrNotOnBranch):
		return &SaveError{Type: SaveNotOnBranchType, Reason: "The session's current branch doesn't have this version. Switch to the branch that has it, then save."}
	case errors.Is(err, artifact.ErrNameTaken):
		return &SaveError{Type: SaveNameTakenType, Reason: "An artifact here already has that name. Choose another."}
	case errors.Is(err, artifact.ErrInvalidName):
		return &SaveError{Type: SaveNameType, Reason: `That name can't be used. A name is 1 to 255 bytes long, has no slash, backslash, or control character, and isn't "." or "..".`}
	case errors.Is(err, artifact.ErrRefused):
		return &SaveError{Type: SaveRefusedType, Reason: sentence(checkText(err), checkRefused)}
	case errors.Is(err, session.ErrMissingBytes):
		return &SaveError{Type: SaveMissingType, Reason: "The version's file is missing, so it can't be copied."}
	}
	return err
}

func busy(why error) error {
	reason := "A failed answer left a call with no output, so this branch can't go on. Edit or fork an earlier message to go on from there."
	switch {
	case errors.Is(why, ErrRunning):
		reason = "An answer is running. Save once it ends."
	case errors.Is(why, ErrWaiting):
		reason = "The session waits on your decisions. Make them, then save once the answer ends."
	case errors.Is(why, ErrUnfinished):
		reason = "The last answer was cut off. Continue it, then save once it ends."
	}
	return &SaveError{Type: SaveBusyType, Reason: reason}
}

type joined interface {
	error
	Unwrap() []error
}

func checkText(err error) string {
	refused, ok := errors.AsType[joined](err)
	if !ok {
		return ""
	}
	causes := refused.Unwrap()
	return causes[len(causes)-1].Error()
}

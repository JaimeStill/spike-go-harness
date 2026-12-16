package artifact

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

var (
	// ErrBusy is matched by the error of SaveEdit and SaveCopy while an answer of the session is unfinished, as
	// session.Session.Unfinished has it, or a call on its current branch has no output.
	ErrBusy = errors.New("an answer is unfinished, or a call waits for its output")
	// ErrNotOnBranch is matched by SaveEdit's error for a name that the current branch has no artifact of, and
	// by SaveCopy's for a version that isn't on it.
	ErrNotOnBranch = errors.New("the current branch doesn't hold it")
	// ErrInvalidName is matched by SaveCopy's error for a name that session.Artifact's Name doesn't allow.
	ErrInvalidName = errors.New("the new name can't be used")
	// ErrNameTaken is matched by SaveCopy's error for a name that the current branch has an artifact of.
	ErrNameTaken = errors.New("the current branch has an artifact of the new name")
)

// StaleError is SaveEdit's error for an edit that didn't begin from the newest version of its name.
type StaleError struct {
	// Newest is the newest version of the name on the current branch. To save the edit all the same, call
	// SaveEdit again from it.
	Newest session.ArtifactVersion
}

func (e *StaleError) Error() string {
	return fmt.Sprintf("the edit didn't begin from the newest version on the current branch, version %d", e.Newest.Version)
}

// RefusedError is the error of SaveEdit and SaveCopy for a file that its type's Check refused.
type RefusedError struct {
	// Media is the Media of the Type whose Check it was.
	Media string
	// Err is the Check's own error, which the RefusedError matches too.
	Err error
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("the type's check refused it as %s: %v", e.Media, e.Err)
}

// Unwrap returns Err.
func (e *RefusedError) Unwrap() error { return e.Err }

// Saved is what SaveEdit and SaveCopy stored.
type Saved struct {
	// Version is the new version, whose SavedBy is protocol.RoleUser.
	Version session.ArtifactVersion
	// Entries are the two entries stored, the call's and its output's.
	Entries []session.Entry
	// Note is the note of the type's Check, or "" for none. It is for the person, and the model isn't told it.
	Note string
}

const toolName = "save_artifact"

type saveArguments struct {
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
}

type making struct {
	file    session.Artifact
	version int
	did     string
	restore string
}

// SaveEdit saves data, a person's edit of the artifact version from, as the next version of its name on sess's
// current branch. The host calls it once the person's answer is done, and keeps it from overlapping one that
// runs or starts.
//
// The edit is refused, with a *StaleError, unless from is the newest version of its name on the branch. The
// version is known by its Entry and Index, since its number may be another version's on another branch. The
// bytes may be the same as the version's, and have no limit of size here.
//
// # What is stored
//
// The media type is the one Types.MediaType returns for the earlier version's and the name, and the Check of
// its type runs on data. The version is then stored as a call of save_artifact and the call's output, in one
// append, with no session.ToolStart. The output tells the model that the person saved the version and that it
// made no call itself, has the version's session.ArtifactVersion.Line, and says to restore the file before
// working on it. It doesn't hold the changed text. Nothing is written to the session's scratch. The call's id
// carries no meaning: the version's SavedBy is what says that a person saved it.
//
// # Errors
//
// An error matches ErrBusy or ErrNotOnBranch, or is a *StaleError or a *RefusedError, when the edit is refused,
// and nothing is stored then. Any other is session.Session.AppendAt's. One matching store.ErrConflict says that
// another Session or process has changed the stream, and the host calls SaveEdit again with the session opened
// anew.
//
// SaveEdit is safe for concurrent use with one sess. When something else changes sess before the version is
// stored, SaveEdit decides again by what the branch then holds, and runs the Check again. So of two edits saved
// at once from one version, one is stored and the other is refused with a *StaleError. A Check's panic is
// SaveEdit's own, and stores nothing.
func SaveEdit(ctx context.Context, sess *session.Session, types Types, from session.ArtifactVersion, data []byte) (Saved, error) {
	saved, err := save(ctx, sess, types, func(held []session.ArtifactVersion) (making, error) {
		newest, ok := newestOf(held, from.Name)
		if !ok {
			return making{}, ErrNotOnBranch
		}
		if !same(newest, from) {
			return making{}, &StaleError{Newest: newest}
		}
		return making{
			file:    session.Artifact{Name: newest.Name, Type: types.MediaType(newest.Type, newest.Name), Data: data},
			version: newest.Version + 1,
			did:     fmt.Sprintf("The person edited %q and saved it as a new version", newest.Name),
			restore: "Any copy of it in your space is out of date",
		}, nil
	})
	if err != nil {
		return Saved{}, fmt.Errorf("artifact: saving an edit of %q: %w", from.Name, err)
	}
	return saved, nil
}

// SaveCopy saves the bytes of from, any version on sess's current branch, as version 1 of the artifact called
// name, for a person. It is SaveEdit in all else, but that the output tells the model which version the person
// copied.
//
// The media type is the one Types.MediaType returns for the version's and the new name, so a Markdown file
// copied under a slide deck's name is a deck, and the Check of that type runs on the bytes.
//
// An error matches ErrBusy, ErrNotOnBranch, ErrInvalidName, or ErrNameTaken, or is a *RefusedError, when the copy
// is refused, and matches session.ErrMissingBytes when the store lacks the version's bytes. Nothing is stored then. Any
// other is as SaveEdit's is.
func SaveCopy(ctx context.Context, sess *session.Session, types Types, from session.ArtifactVersion, name string) (Saved, error) {
	saved, err := save(ctx, sess, types, func(held []session.ArtifactVersion) (making, error) {
		at := slices.IndexFunc(held, func(v session.ArtifactVersion) bool { return same(v, from) })
		if at < 0 {
			return making{}, ErrNotOnBranch
		}
		source := held[at]
		file := session.Artifact{Name: name, Type: types.MediaType(source.Type, name)}
		if err := file.Validate(); err != nil {
			return making{}, fmt.Errorf("%w: %w", ErrInvalidName, err)
		}
		if _, taken := newestOf(held, name); taken {
			return making{}, ErrNameTaken
		}
		var err error
		if file.Data, err = read(ctx, sess, source); err != nil {
			return making{}, err
		}
		return making{
			file:    file,
			version: 1,
			did:     fmt.Sprintf("The person copied version %d of %q and saved it as a new artifact, %q", source.Version, source.Name, name),
			restore: "Any file of that name in your space isn't this one",
		}, nil
	})
	if err != nil {
		return Saved{}, fmt.Errorf("artifact: copying %q to %q: %w", from.Name, name, err)
	}
	return saved, nil
}

func newestOf(held []session.ArtifactVersion, name string) (session.ArtifactVersion, bool) {
	for _, v := range slices.Backward(held) {
		if v.Name == name {
			return v, true
		}
	}
	return session.ArtifactVersion{}, false
}

func same(a, b session.ArtifactVersion) bool { return a.Entry == b.Entry && a.Index == b.Index }

func read(ctx context.Context, sess *session.Session, v session.ArtifactVersion) ([]byte, error) {
	body, err := sess.OpenArtifact(ctx, v.Entry, v.Index)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(body)
	return data, errors.Join(err, body.Close())
}

func save(ctx context.Context, sess *session.Session, types Types, decide func(held []session.ArtifactVersion) (making, error)) (Saved, error) {
	for {
		at := sess.Position()
		if sess.Unfinished() || len(sess.Unanswered()) > 0 {
			return Saved{}, ErrBusy
		}
		m, err := decide(session.Artifacts(sess.Branch()))
		if err != nil {
			return Saved{}, err
		}
		note, err := types.check(m.file)
		if err != nil {
			return Saved{}, err
		}
		saved, err := m.store(ctx, sess, at)
		if errors.Is(err, store.ErrConflict) && sess.Position() != at {
			continue
		}
		saved.Note = note
		return saved, err
	}
}

func (l Types) check(file session.Artifact) (note string, err error) {
	registered, ok := l.Match(file.Type)
	if !ok || registered.Check == nil {
		return "", nil
	}
	if note, err = registered.Check(file.Data); err != nil {
		return "", &RefusedError{Media: registered.Media, Err: err}
	}
	return note, nil
}

func (m making) store(ctx context.Context, sess *session.Session, at store.Position) (Saved, error) {
	arguments, err := json.Marshal(saveArguments{Path: m.file.Name, MediaType: m.file.Type})
	if err != nil {
		return Saved{}, err
	}
	made := session.ArtifactVersion{
		Name: m.file.Name, Version: m.version, Type: m.file.Type, Size: int64(len(m.file.Data)), SavedBy: protocol.RoleUser,
	}
	id := "edit_" + rand.Text()
	entries, err := sess.AppendAt(ctx, at,
		session.Item{Item: protocol.FunctionCall{CallID: id, Name: toolName, Arguments: string(arguments)}},
		session.Item{
			Item:      protocol.FunctionCallOutput{CallID: id, OutputParts: []protocol.ContentPart{protocol.InputText{Text: m.told(made)}}},
			Artifacts: []session.Artifact{m.file},
			SavedBy:   made.SavedBy,
		})
	if err != nil {
		return Saved{}, err
	}
	made.Entry = entries[1].ID
	return Saved{Version: made, Entries: entries}, nil
}

func (m making) told(made session.ArtifactVersion) string {
	return filetext.Join(
		fmt.Sprintf("%s: you didn't call %s yourself.", m.did, toolName),
		made.Line(),
		fmt.Sprintf("%s: call restore_artifact with the name %q before you work on the file.", m.restore, made.Name),
	)
}

package session

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"
)

// Artifact is one artifact of an Item: a named file that a function call output came with. Session.Append
// takes it with its Data, stores the bytes in Sessions.Blobs, and leaves a stored entry's Artifact with its
// Size instead.
type Artifact struct {
	// Name is the artifact's name, kept exactly. It is a plain file name: valid UTF-8 of 1 to 255 bytes,
	// not "." or "..", with no slash, backslash, or control character. Two names are the same when their
	// bytes are.
	Name string
	// Type is the media type of the bytes, kept exactly as given, its case and parameters included, such as
	// "text/markdown; charset=utf-8". It is any valid UTF-8 that mime.ParseMediaType accepts, that has a
	// type and a subtype, and that has no control character, such as a line break between parameters.
	Type string
	// Size is how many bytes there are. Session.Append sets it, and refuses an Artifact that has one.
	Size int64
	// Data is the bytes to store, of which there may be none. It is empty in a stored entry, whose bytes
	// Session.OpenArtifact opens.
	Data []byte
}

// Validate returns an error unless a's Name and Type are as their documentation says. It is the check
// Session.Append makes of each.
func (a Artifact) Validate() error {
	if !plainName(a.Name) {
		return fmt.Errorf("the name %q isn't a plain file name; want one of at most %d bytes of UTF-8, not \".\" or \"..\", with no slash, backslash, or control character", a.Name, maxName)
	}
	if !utf8.ValidString(a.Type) || !isMediaType(a.Type) {
		return fmt.Errorf("the type %q isn't a media type, such as text/markdown", a.Type)
	}
	if strings.ContainsFunc(a.Type, unicode.IsControl) {
		return fmt.Errorf("the type %q has a control character, such as a line break; put a space between parameters", a.Type)
	}
	return nil
}

func isMediaType(s string) bool {
	kind, _, err := mime.ParseMediaType(s)
	return err == nil && strings.Contains(kind, "/")
}

func cloneArtifacts(artifacts []Artifact) []Artifact {
	c := slices.Clone(artifacts)
	for i := range c {
		c[i].Data = slices.Clone(c[i].Data)
	}
	return c
}

// ArtifactVersion is one version of an artifact on a branch, as Artifacts numbers it.
type ArtifactVersion struct {
	// Entry is the ID of the entry whose Item holds the version.
	Entry string
	// Index is the version's index in that Item's Artifacts.
	Index int
	// Name is the artifact's name, as Artifact's Name describes.
	Name string
	// Version is the version's number among those of its name on the branch, from 1.
	Version int
	// Type is the media type of the bytes, as Artifact's Type describes.
	Type string
	// Size is how many bytes there are.
	Size int64
	// SavedBy is the role that saved the version, protocol.RoleUser or protocol.RoleAssistant and never empty,
	// as Item's SavedBy describes.
	SavedBy protocol.Role
}

// Line returns what the model is told of v, such as "[artifact summary saved as version 2, text/markdown, 12
// KB]". The size is in bytes below 1,000 of them, in whole KB of 1,000 bytes below 1,000,000, and in whole MB
// of 1,000,000 bytes from there, rounded down.
func (v ArtifactVersion) Line() string {
	size := fmt.Sprintf("%d bytes", v.Size)
	switch {
	case v.Size >= 1_000_000:
		size = fmt.Sprintf("%d MB", v.Size/1_000_000)
	case v.Size >= 1_000:
		size = fmt.Sprintf("%d KB", v.Size/1_000)
	}
	return fmt.Sprintf("[artifact %s saved as version %d, %s, %s]", v.Name, v.Version, v.Type, size)
}

// Artifacts returns the artifacts that branch holds, in its order, each with its version: every Artifact of
// the items of a whole branch, as Session.Branch returns it. The versions of a name are counted from 1, so a
// name saved again makes its next version. A version keeps its number for as long as its branch goes on,
// since an append changes none, and on a fork that copies its entry. Two branches that part number what each
// saves since on its own. Entries that aren't items change no version, and may be left out.
func Artifacts(branch []Entry) []ArtifactVersion {
	var versions []ArtifactVersion
	latest := map[string]int{}
	for _, e := range branch {
		stored, _ := e.Data.(Item)
		for i, a := range stored.Artifacts {
			latest[a.Name]++
			versions = append(versions, ArtifactVersion{
				Entry: e.ID, Index: i, Name: a.Name, Version: latest[a.Name], Type: a.Type, Size: a.Size,
				SavedBy: cmp.Or(stored.SavedBy, protocol.RoleAssistant),
			})
		}
	}
	return versions
}

// OpenArtifact opens the bytes of the artifact at index of the Item that entry holds, as an
// ArtifactVersion's Entry and Index name it, and the caller closes them. The entry may be on any branch.
//
// Bytes that are missing are an error matching ErrMissingBytes, and no other failure is. An entry the
// Session doesn't hold is an error matching ErrUnknownEntry.
func (s *Session) OpenArtifact(ctx context.Context, entry string, index int) (io.ReadCloser, error) {
	s.mu.RLock()
	n, ok := s.tree.entries[entry]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("session: opening an artifact of %q: %w %q", s.id, ErrUnknownEntry, entry)
	}
	return s.sessions.OpenArtifact(ctx, s.id, n.Entry, index)
}

// OpenArtifact is Session.OpenArtifact for a caller that holds an entry of the session with id and not the
// session open, such as one that Read yielded. It looks for the bytes as Part does, and reads no stream.
func (s Sessions) OpenArtifact(ctx context.Context, id string, entry Entry, index int) (io.ReadCloser, error) {
	body, err := s.openArtifact(ctx, id, entry, index)
	if err != nil {
		return nil, fmt.Errorf("session: opening artifact %d of entry %q of %q: %w", index, entry.ID, id, err)
	}
	return body, nil
}

func (s Sessions) openArtifact(ctx context.Context, id string, entry Entry, index int) (io.ReadCloser, error) {
	item, _ := entry.Data.(Item)
	if index < 0 || index >= len(item.Artifacts) {
		return nil, fmt.Errorf("the entry has %d artifacts", len(item.Artifacts))
	}
	return s.openBlob(ctx, blobKey(id, entry.ID, artifactBlob, index))
}

func (e *Entry) takeArtifacts(id string) ([]upload, error) {
	item, _ := e.Data.(Item)
	if len(item.Artifacts) == 0 {
		return nil, nil
	}
	var uploads []upload
	var failed error
	artifacts := slices.Clone(item.Artifacts)
	for i, a := range artifacts {
		if a.Size != 0 {
			failed = errors.Join(failed, fmt.Errorf("artifact %d: it has a Size, which refers to another entry's bytes; give its Data alone", i+1))
		}
		uploads = append(uploads, upload{blobKey(id, e.ID, artifactBlob, i), func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(a.Data)), nil
		}})
		artifacts[i].Size = int64(len(a.Data))
	}
	item.Artifacts = artifacts
	e.Data = item
	return uploads, failed
}

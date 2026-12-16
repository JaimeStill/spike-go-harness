package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/session"
)

const (
	fileCaching = "private, max-age=31536000, immutable"
	clipSandbox = "sandbox allow-same-origin"
	sandbox     = "sandbox"
	filePolicy  = "; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'"
)

var (
	clipTypes     = []string{"audio/wav", "audio/wave", "audio/x-wav", "audio/mpeg", "audio/mp3"}
	typesByFormat = map[protocol.AudioFormat]string{
		protocol.AudioFormatWAV: "audio/wav",
		protocol.AudioFormatMP3: "audio/mpeg",
	}
)

// File is the stored bytes of an image, an audio clip, or an artifact, opened to be read.
type File struct {
	// Name is the name the file is saved under: an artifact's own, or "image" or "clip".
	Name string
	// Type is the media type of the bytes, as it was stored; empty when it isn't known.
	Type string
	// Size is how many bytes there are.
	Size int64
	// Body is the bytes, which the caller closes. Those of a clip can be read from any place when Body
	// is an io.Seeker too.
	Body io.ReadCloser
}

// ArtifactLink is one version of an artifact, as the [Item] of the output it came with shows it.
type ArtifactLink struct {
	// Name is the artifact's name.
	Name string `json:"name"`
	// Version is the version's number among those of its name on the branch, from 1.
	Version int `json:"version"`
	// Href is where the bytes are served, the URL of its [Artifact].
	Href string `json:"href"`
	// Page is where a page that shows the version is served, the Page of its [Artifact]; empty when it has none.
	Page string `json:"page,omitzero"`
}

// Artifact is one version of an artifact, as the artifact list shows it.
type Artifact struct {
	// Entry is the ID of the entry that holds the version, the id of its output's Item.
	Entry string `json:"entry"`
	// Index is the version's index among the artifacts of its output.
	Index int `json:"index"`
	// Name is the artifact's name.
	Name string `json:"name"`
	// Version is the version's number among those of its name on the branch, from 1.
	Version int `json:"version"`
	// MediaType is the media type the version was saved with.
	MediaType string `json:"media_type"`
	// Size is how many bytes there are.
	Size int64 `json:"size"`
	// SavedBy is who saved the version: "user" for a person's edit or copy, and "assistant" for a tool's save.
	SavedBy string `json:"saved_by"`
	// URL is where the bytes are served, as [Service].Base has it.
	URL string `json:"url"`
	// Page is where a page that shows the version is served, as [Service.Page] makes it; empty when its type in
	// [Service].Types has no Show, and when it is of none of them.
	Page string `json:"page,omitzero"`
}

// Versions is an artifact of a branch: its name, and its versions, the newest first.
type Versions struct {
	Name     string     `json:"name"`
	Versions []Artifact `json:"versions"`
}

type whole struct{ *bytes.Reader }

func (whole) Close() error { return nil }

func (s *Service) sessionURL(id string) string { return s.Base + "/sessions/" + id }

func partURL(session, entry string, index int) string {
	return session + "/entries/" + entry + "/parts/" + strconv.Itoa(index)
}

func artifactURL(session, entry string, index int) string {
	return session + "/entries/" + entry + "/artifacts/" + strconv.Itoa(index)
}

func (s *Service) artifactsOf(id string, branch []session.Entry) []Artifact {
	var out []Artifact
	for _, v := range session.Artifacts(branch) {
		out = append(out, s.artifactOf(id, v))
	}
	return out
}

func (s *Service) artifactOf(id string, v session.ArtifactVersion) Artifact {
	a := Artifact{
		Entry: v.Entry, Index: v.Index, Name: v.Name, Version: v.Version, MediaType: v.Type, Size: v.Size,
		SavedBy: string(v.SavedBy), URL: artifactURL(s.sessionURL(id), v.Entry, v.Index),
	}
	if typ, _ := s.Types.Match(v.Type); typ.Show != nil {
		a.Page = a.URL + "/page"
	}
	return a
}

func countArtifacts(branch []session.Entry) int {
	names := map[string]bool{}
	for _, v := range session.Artifacts(branch) {
		names[v.Name] = true
	}
	return len(names)
}

// Artifacts returns the artifacts on the current branch of the session with id, the last saved first,
// each with its versions. A session the store doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Artifacts(ctx context.Context, id string) ([]Versions, error) {
	sess, err := s.sessions.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []Versions{}
	for _, a := range slices.Backward(s.artifactsOf(id, sess.Branch())) {
		at := slices.IndexFunc(out, func(v Versions) bool { return v.Name == a.Name })
		if at < 0 {
			at, out = len(out), append(out, Versions{Name: a.Name})
		}
		out[at].Versions = append(out[at].Versions, a)
	}
	return out, nil
}

// Part opens the bytes of the image or the clip at index of the message or the output that entry holds,
// on any branch of the session with id. An entry the session doesn't hold, or an index of no image or
// clip with stored bytes, is refused with ErrNoPart, and bytes that are missing with ErrMissingFile. A
// session the store doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Part(ctx context.Context, id, entry string, index int) (File, error) {
	e, ok, err := s.stored(ctx, id, entry)
	if err != nil {
		return File{}, err
	}
	parts := mediaParts(e)
	if !ok || index < 0 || index >= len(parts) {
		return File{}, ErrNoPart
	}
	f := File{}
	switch parts[index].(type) {
	case protocol.InputImage:
		f.Name = "image"
	case protocol.InputAudio:
		f.Name = "clip"
	default:
		return File{}, ErrNoPart
	}
	part, err := s.sessions.Part(ctx, id, e, index)
	if errors.Is(err, session.ErrMissingBytes) {
		return File{}, fmt.Errorf("%w: %s", ErrMissingFile, f.Name)
	}
	if err != nil {
		return File{}, fmt.Errorf("chat: reading an image or a clip: %w", err)
	}
	var data []byte
	switch part := part.(type) {
	case protocol.InputImage:
		if f.Type, data, err = session.ImageData(part.ImageURL); err != nil {
			return File{}, ErrNoPart
		}
	case protocol.InputAudio:
		f.Type, data = typesByFormat[part.Format], part.Data
	}
	if len(data) == 0 {
		return File{}, ErrNoPart
	}
	f.Size, f.Body = int64(len(data)), whole{bytes.NewReader(data)}
	return f, nil
}

// Artifact opens the bytes of the artifact at index of those the output that entry holds came with, on
// any branch of the session with id. An entry the session doesn't hold, or an index of no artifact, is
// refused with ErrNoArtifact, and bytes that are missing with ErrMissingFile. A session the store
// doesn't hold is an error matching store.ErrNotFound.
func (s *Service) Artifact(ctx context.Context, id, entry string, index int) (File, error) {
	e, a, err := s.artifactAt(ctx, id, entry, index)
	if err != nil {
		return File{}, err
	}
	body, err := s.sessions.OpenArtifact(ctx, id, e, index)
	if errors.Is(err, session.ErrMissingBytes) {
		return File{}, fmt.Errorf("%w: artifact %q", ErrMissingFile, a.Name)
	}
	if err != nil {
		return File{}, fmt.Errorf("chat: opening an artifact: %w", err)
	}
	return File{Name: a.Name, Type: a.Type, Size: a.Size, Body: body}, nil
}

func (s *Service) artifactAt(ctx context.Context, id, entry string, index int) (session.Entry, session.Artifact, error) {
	e, ok, err := s.stored(ctx, id, entry)
	if err != nil {
		return session.Entry{}, session.Artifact{}, err
	}
	item, _ := e.Data.(session.Item)
	if !ok || index < 0 || index >= len(item.Artifacts) {
		return session.Entry{}, session.Artifact{}, ErrNoArtifact
	}
	return e, item.Artifacts[index], nil
}

func (s *Service) stored(ctx context.Context, id, entry string) (session.Entry, bool, error) {
	n, ok, err := s.entry(ctx, id, entry)
	if err != nil || !ok {
		return session.Entry{}, false, err
	}
	for e, err := range s.sessions.Read(ctx, id, n.at-1) {
		if err != nil {
			return session.Entry{}, false, fmt.Errorf("chat: reading an entry: %w", err)
		}
		if e.ID == entry {
			return e, true, nil
		}
	}
	return session.Entry{}, false, nil
}

func mediaParts(e session.Entry) []protocol.ContentPart {
	stored, _ := e.Data.(session.Item)
	switch item := stored.Item.(type) {
	case protocol.Message:
		return item.Content
	case protocol.FunctionCallOutput:
		return item.OutputParts
	}
	return nil
}

func wholeMessage(ctx context.Context, sess *session.Session, e session.Entry) (protocol.Message, error) {
	message, _ := asPersonMessage(e)
	var missing []string
	for _, m := range session.Media([]session.Entry{e}) {
		part, err := sess.Part(ctx, m.Entry, m.Index)
		switch {
		case errors.Is(err, session.ErrMissingBytes):
			kind := "image"
			if _, clip := m.Part.(protocol.InputAudio); clip {
				kind = "clip"
			}
			missing = append(missing, fmt.Sprintf("%s %d", kind, m.Number))
		case err != nil:
			return protocol.Message{}, fmt.Errorf("chat: loading an image or a clip: %w", err)
		default:
			message.Content[m.Index] = part
		}
	}
	if len(missing) > 0 {
		return protocol.Message{}, fmt.Errorf("%w: %s", ErrCantEdit, strings.Join(missing, ", "))
	}
	return message, nil
}

func sendFile(w http.ResponseWriter, r *http.Request, f File) error {
	defer func() { _ = f.Body.Close() }()
	kind, params, _ := mime.ParseMediaType(f.Type)
	contentType, isClip := mime.FormatMediaType(kind, params), slices.Contains(clipTypes, kind)
	h := w.Header()
	h.Set("Cache-Control", fileCaching)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", sandbox+filePolicy)
	if isClip {
		h.Set("Content-Security-Policy", clipSandbox+filePolicy)
	} else if !slices.Contains(imageTypes, kind) {
		h.Set("Content-Disposition", web.Attachment(f.Name))
	}
	etag := strconv.Quote(r.URL.Path)
	if clip, ok := f.Body.(io.ReadSeeker); ok && isClip {
		h.Set("Content-Type", contentType)
		h.Set("ETag", etag)
		http.ServeContent(w, r, "", time.Time{}, clip)
		return nil
	}
	return web.WriteObject(w, r, web.Object{ContentType: contentType, Size: f.Size, ETag: etag},
		func() (io.ReadCloser, error) { return f.Body, nil })
}

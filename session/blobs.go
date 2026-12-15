package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

const (
	blobsName = ".artifacts"

	dataScheme   = "data:"
	base64Marker = ";base64,"
	unknownType  = "application/octet-stream"

	partBlob     = "part-"
	artifactBlob = "artifact-"
)

// ErrMissingBytes is the error that reading an image or audio clip, or opening an artifact, matches when
// Sessions.Blobs doesn't hold its bytes. It matches store.ErrNotFound too.
var ErrMissingBytes = errors.New("session: the bytes are missing")

var errDataURL = errors.New("an image's data URL isn't base64 with a media type")

// ImageData returns the media type and the bytes of an image's URL when that is a base64 data URL, and is
// the check that it is one. The media type is as the URL gives it, and is empty when the URL is no base64
// data URL with a media type. An error with a media type says that the URL's data alone is at fault: it is
// empty, or isn't base64.
func ImageData(url string) (mediaType string, data []byte, err error) {
	rest, isData := cutScheme(url)
	if !isData {
		return "", nil, errDataURL
	}
	mediaType, encoded, err := cutMediaType(rest)
	if err != nil {
		return "", nil, err
	}
	data, err = base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return mediaType, nil, invalidData(err)
	}
	if len(data) == 0 {
		return mediaType, nil, errors.New("an image's data URL holds no data")
	}
	return mediaType, data, nil
}

func cutScheme(url string) (rest string, isData bool) {
	if len(url) < len(dataScheme) || !strings.EqualFold(url[:len(dataScheme)], dataScheme) {
		return "", false
	}
	return url[len(dataScheme):], true
}

func cutMediaType(rest string) (mediaType, encoded string, err error) {
	mediaType, encoded, isBase64 := strings.Cut(rest, base64Marker)
	if !isBase64 || !isMediaType(mediaType) {
		return "", "", errDataURL
	}
	return mediaType, encoded, nil
}

func invalidData(err error) error {
	return fmt.Errorf("an image's data URL holds no valid base64 data: %w", err)
}

// Part returns the part at index of the message or function call output that entry holds, whole: an image
// has its data URL and an audio clip its Data, read from Sessions.Blobs when the entry's Item has a Blob
// for it. Any other part is as the entry has it. The entry may be on any branch.
//
// Bytes that are missing are an error matching ErrMissingBytes, and no other failure is. An entry the
// Session doesn't hold is an error matching ErrUnknownEntry.
func (s *Session) Part(ctx context.Context, entry string, index int) (protocol.ContentPart, error) {
	s.mu.RLock()
	n, ok := s.tree.entries[entry]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("session: reading a part of %q: %w %q", s.id, ErrUnknownEntry, entry)
	}
	return s.sessions.Part(ctx, s.id, n.Entry, index)
}

// Part is Session.Part for a caller that holds an entry of the session with id and not the session open,
// such as one that Read yielded. It reads no stream, and uses Blobs, or the default that Program or
// ScratchDir selects, alone.
func (s Sessions) Part(ctx context.Context, id string, entry Entry, index int) (protocol.ContentPart, error) {
	part, err := s.part(ctx, id, entry, index)
	if err != nil {
		return nil, fmt.Errorf("session: reading part %d of entry %q of %q: %w", index, entry.ID, id, err)
	}
	return part, nil
}

func (s Sessions) part(ctx context.Context, id string, entry Entry, index int) (protocol.ContentPart, error) {
	item, _ := entry.Data.(Item)
	parts := partsOf(item.Item)
	if index < 0 || index >= len(parts) {
		return nil, fmt.Errorf("the entry has %d parts", len(parts))
	}
	part := cloneParts(parts[index : index+1])[0]
	at := slices.IndexFunc(item.Blobs, func(b Blob) bool { return b.Part == index })
	if at < 0 {
		return part, nil
	}
	body, err := s.openBlob(ctx, blobKey(id, entry.ID, partBlob, index))
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	switch whole := part.(type) {
	case protocol.InputImage:
		whole.ImageURL = protocol.DataURL(item.Blobs[at].Type, data)
		return whole, nil
	case protocol.InputAudio:
		whole.Data = data
		return whole, nil
	}
	return nil, fmt.Errorf("a blob of a %T", part)
}

type upload struct {
	key  string
	open func(context.Context) (io.ReadCloser, error)
}

func (e *Entry) takeBytes(id string) ([]upload, error) {
	parts, err := e.takeParts(id)
	artifacts, failed := e.takeArtifacts(id)
	return append(parts, artifacts...), errors.Join(err, failed)
}

func (e *Entry) takeParts(id string) ([]upload, error) {
	item, _ := e.Data.(Item)
	if len(item.Blobs) > 0 {
		return nil, errors.New("its item has Blobs, which refer to another entry's bytes; give its parts whole")
	}
	var uploads []upload
	var failed error
	parts := slices.Clone(partsOf(item.Item))
	for i, part := range parts {
		left, blob, read, err := detach(part)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("content part %d: %w", i+1, err))
		}
		if read == nil {
			continue
		}
		blob.Part, parts[i] = i, left
		item.Blobs = append(item.Blobs, blob)
		uploads = append(uploads, upload{blobKey(id, e.ID, partBlob, i), func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(read()), nil
		}})
	}
	if len(uploads) > 0 {
		item.Item = withParts(item.Item, parts)
		e.Data = item
	}
	return uploads, failed
}

func detach(part protocol.ContentPart) (left protocol.ContentPart, blob Blob, read func() io.Reader, err error) {
	switch part := part.(type) {
	case protocol.InputAudio:
		if len(part.Data) == 0 {
			return nil, Blob{}, nil, nil
		}
		data := part.Data
		part.Data = nil
		return part, Blob{Type: clipType(part.Format), Size: int64(len(data))}, func() io.Reader { return bytes.NewReader(data) }, nil
	case protocol.InputImage:
		rest, isData := cutScheme(part.ImageURL)
		if !isData {
			return nil, Blob{}, nil, nil
		}
		mediaType, encoded, err := cutMediaType(rest)
		if err != nil {
			return nil, Blob{}, nil, err
		}
		read := func() io.Reader { return base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)) }
		size, err := io.Copy(io.Discard, read())
		if err != nil {
			return nil, Blob{}, nil, invalidData(err)
		}
		part.ImageURL = ""
		return part, Blob{Type: strings.Clone(mediaType), Size: size}, read, nil
	}
	return nil, Blob{}, nil, nil
}

func clipType(format protocol.AudioFormat) string {
	switch format {
	case protocol.AudioFormatWAV:
		return "audio/wav"
	case protocol.AudioFormatMP3:
		return "audio/mpeg"
	}
	return unknownType
}

func emptied(part protocol.ContentPart) bool {
	switch part := part.(type) {
	case protocol.InputImage:
		return part.ImageURL == ""
	case protocol.InputAudio:
		return part.Data == nil
	}
	return false
}

func withParts(item protocol.Item, parts []protocol.ContentPart) protocol.Item {
	switch item := item.(type) {
	case protocol.Message:
		item.Content = parts
		return item
	case protocol.FunctionCallOutput:
		item.OutputParts = parts
		return item
	}
	return item
}

func (s *Session) copying(to string, nodes []node) []upload {
	var uploads []upload
	for i := range nodes {
		e := &nodes[i].Entry
		item, _ := e.Data.(Item)
		if len(item.Blobs) == 0 {
			taken, _ := e.takeParts(to)
			uploads = append(uploads, taken...)
		}
		for _, b := range item.Blobs {
			uploads = append(uploads, s.copyOf(to, e.ID, partBlob, b.Part))
		}
		for n := range item.Artifacts {
			uploads = append(uploads, s.copyOf(to, e.ID, artifactBlob, n))
		}
	}
	return uploads
}

func (s *Session) copyOf(to, entry, kind string, index int) upload {
	return upload{blobKey(to, entry, kind, index), func(ctx context.Context) (io.ReadCloser, error) {
		return s.sessions.openBlob(ctx, blobKey(s.id, entry, kind, index))
	}}
}

func (s Sessions) store(ctx context.Context, id string, at store.Position, records []store.Record, uploads []upload) (store.Position, error) {
	if len(uploads) == 0 {
		return s.Streams.Append(ctx, prefix+id, at, records...)
	}
	if _, err := s.Streams.Append(ctx, prefix+id, at); err != nil {
		return 0, err
	}
	blobs, done, err := s.openBlobs(true)
	if err != nil {
		return 0, err
	}
	defer done()
	tried, err := putAll(ctx, blobs, uploads)
	if err == nil {
		at, err = s.Streams.Append(ctx, prefix+id, at, records...)
		if err == nil || !errors.Is(err, store.ErrConflict) {
			return at, err
		}
	}
	for _, u := range uploads[:tried] {
		err = errors.Join(err, blobs.Delete(context.WithoutCancel(ctx), u.key))
	}
	return 0, err
}

func putAll(ctx context.Context, blobs store.Blobs, uploads []upload) (tried int, err error) {
	for i, u := range uploads {
		if err := put(ctx, blobs, u); err != nil {
			return i + 1, fmt.Errorf("storing the bytes of an image, a clip, or an artifact: %w", err)
		}
	}
	return len(uploads), ctx.Err()
}

func put(ctx context.Context, blobs store.Blobs, u upload) error {
	body, err := u.open(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	return blobs.Put(ctx, u.key, body)
}

func (s Sessions) openBlobs(create bool) (blobs store.Blobs, done func(), err error) {
	if s.Blobs != nil {
		return s.Blobs, func() {}, nil
	}
	if s.Program == "" && s.ScratchDir == "" {
		return nil, nil, errors.New("there is no place for the bytes of images, clips, and artifacts; set Sessions.Blobs, Sessions.Program, or Sessions.ScratchDir")
	}
	dir, err := s.blobsDir(create)
	if err != nil {
		return nil, nil, err
	}
	opened, err := jsonl.Open(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("%w; set Sessions.Blobs to keep the bytes of images, clips, and artifacts elsewhere", err)
	}
	return opened.Blobs(), func() { _ = opened.Close() }, nil
}

func (s Sessions) blobsDir(create bool) (string, error) {
	root, err := s.scratchRoot(create)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	dir, err := s.openIn(root, blobsName, false)
	if err == nil {
		err = dir.Close()
	} else if create && errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return filepath.Join(root.Name(), blobsName), err
}

func (s Sessions) openBlob(ctx context.Context, key string) (io.ReadCloser, error) {
	blobs, done, err := s.openBlobs(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %w: blob %q, with no directory of blobs: %w", ErrMissingBytes, store.ErrNotFound, key, err)
	}
	if err != nil {
		return nil, err
	}
	defer done()
	body, err := blobs.Open(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w: %w", ErrMissingBytes, err)
	}
	return body, err
}

func (s Sessions) deleteBlobs(ctx context.Context, id string) error {
	keys, err := s.blobKeys(ctx, id)
	if err != nil || len(keys) == 0 {
		return err
	}
	blobs, done, err := s.openBlobs(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer done()
	for _, key := range keys {
		if err := blobs.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (s Sessions) blobKeys(ctx context.Context, id string) ([]string, error) {
	var keys []string
	for stored, err := range s.Streams.Read(ctx, prefix+id, 0) {
		if errors.Is(err, jsonl.ErrCorrupt) {
			break
		}
		if err != nil {
			return nil, err
		}
		if stored.Kind != itemKind {
			continue
		}
		var p struct {
			ID    string `json:"id"`
			Blobs []struct {
				Part int `json:"part"`
			} `json:"blobs"`
			Artifacts []jsontext.Value `json:"artifacts"`
		}
		if json.Unmarshal(stored.Payload, &p) != nil {
			continue
		}
		for _, b := range p.Blobs {
			keys = append(keys, blobKey(id, p.ID, partBlob, b.Part))
		}
		for n := range p.Artifacts {
			keys = append(keys, blobKey(id, p.ID, artifactBlob, n))
		}
	}
	return keys, nil
}

func blobKey(id, entry, kind string, index int) string {
	return prefix + keySegment(id) + "/" + keySegment(entry) + "/" + kind + strconv.Itoa(index)
}

func keySegment(id string) string {
	if parsed, err := uuid.Parse(id); err == nil && parsed.String() == id {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))
}

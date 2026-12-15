package session_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

func image(data string) protocol.InputImage {
	return protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte(data))}
}

func clip(data string) protocol.InputAudio {
	return protocol.InputAudio{Data: []byte(data), Format: protocol.AudioFormatWAV}
}

func showing(parts ...protocol.ContentPart) session.Item {
	return item(protocol.Message{Role: protocol.RoleUser, Content: parts})
}

func drawn(id string, parts ...protocol.ContentPart) session.Item {
	return item(protocol.FunctionCallOutput{CallID: id, OutputParts: parts})
}

func partsIn(data session.Data) []protocol.ContentPart {
	held, _ := data.(session.Item)
	switch i := held.Item.(type) {
	case protocol.Message:
		return i.Content
	case protocol.FunctionCallOutput:
		return i.OutputParts
	}
	return nil
}

func keptApart(data session.Data) session.Data {
	held, ok := data.(session.Item)
	if !ok {
		return data
	}
	held = held.Clone()
	parts := partsIn(held)
	types := map[protocol.AudioFormat]string{protocol.AudioFormatWAV: "audio/wav", protocol.AudioFormatMP3: "audio/mpeg"}
	for i, part := range parts {
		switch part := part.(type) {
		case protocol.InputImage:
			if rest, ok := strings.CutPrefix(part.ImageURL, "data:image/png;base64,"); ok {
				size := int64(len(rest)/4*3 - strings.Count(rest, "="))
				held.Blobs = append(held.Blobs, session.Blob{Part: i, Type: "image/png", Size: size})
				part.ImageURL = ""
				parts[i] = part
			}
		case protocol.InputAudio:
			if len(part.Data) > 0 {
				kind := types[part.Format]
				if kind == "" {
					kind = "application/octet-stream"
				}
				held.Blobs = append(held.Blobs, session.Blob{Part: i, Type: kind, Size: int64(len(part.Data))})
				part.Data = nil
				parts[i] = part
			}
		}
	}
	return held
}

func wholeData(t *testing.T, s *session.Session, e session.Entry) session.Data {
	t.Helper()
	held, ok := e.Data.(session.Item)
	if !ok {
		return e.Data
	}
	held = held.Clone()
	held.Blobs = nil
	parts := partsIn(held)
	for i := range parts {
		whole, err := s.Part(t.Context(), e.ID, i)
		if err != nil {
			t.Fatal(err)
		}
		parts[i] = whole
	}
	return held
}

func partKey(id string, e session.Entry, part int) string {
	return fmt.Sprintf("sessions/%s/%s/part-%d", id, e.ID, part)
}

type watchedBlobs struct {
	memory.Blobs
	mu      sync.Mutex
	held    map[string]bool
	puts    int
	failPut int
	failing bool
	onPut   func()
}

func (w *watchedBlobs) Put(ctx context.Context, key string, body io.Reader) error {
	w.mu.Lock()
	w.puts++
	fails := w.puts == w.failPut
	w.mu.Unlock()
	if err := w.Blobs.Put(ctx, key, body); err != nil {
		return err
	}
	w.mu.Lock()
	if w.held == nil {
		w.held = map[string]bool{}
	}
	w.held[key] = true
	w.mu.Unlock()
	if w.onPut != nil {
		w.onPut()
	}
	if fails {
		return errStore
	}
	return nil
}

func (w *watchedBlobs) Delete(ctx context.Context, key string) error {
	if w.failing {
		return errStore
	}
	if err := w.Blobs.Delete(ctx, key); err != nil {
		return err
	}
	w.mu.Lock()
	delete(w.held, key)
	w.mu.Unlock()
	return nil
}

func (w *watchedBlobs) keys() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	keys := []string{}
	for key := range w.held {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func watched() (session.Sessions, *watchedBlobs) {
	blobs := &watchedBlobs{}
	return session.Sessions{Streams: &memory.Streams{}, Blobs: blobs}, blobs
}

func TestImagesAndClipsAreKeptApartFromTheirEntries(t *testing.T) {
	detailed := image("a picture")
	detailed.Detail = protocol.ImageDetailLow
	message := showing(protocol.InputText{Text: "look"}, detailed, clip("a sound"),
		protocol.InputAudio{Data: []byte("song"), Format: protocol.AudioFormatMP3}, protocol.InputImage{ImageURL: "https://example.com/a.png"})
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c := add(t, s, item(call("c1", "{}")))[0]
		answer := drawn("c1", image("drawn"), protocol.InputText{Text: "here"})
		answer.Answers = c.ID
		given := []session.Data{message, answer}
		added := add(t, s, given...)
		equal(t, "the message's blobs", added[0].Data.(session.Item).Blobs, []session.Blob{
			{Part: 1, Type: "image/png", Size: 9}, {Part: 2, Type: "audio/wav", Size: 7}, {Part: 3, Type: "audio/mpeg", Size: 4},
		})
		again := open(t, handle(), s.ID())
		for what, entries := range map[string][]session.Entry{
			"appended": added, "held": s.Branch()[1:], "reopened": again.Branch()[1:], "read": readAfter(t, handle(), s.ID(), c.Position),
		} {
			for i, e := range entries {
				equal(t, what, e.Data, keptApart(given[i]))
			}
		}
		equal(t, "items", s.Items()[1:], []protocol.Item{keptApart(message).(session.Item).Item, keptApart(answer).(session.Item).Item})
		for i, e := range added {
			equal(t, "whole", wholeData(t, s, e), given[i])
			equal(t, "whole, reopened", wholeData(t, again, e), given[i])
			for n, want := range partsIn(given[i]) {
				got, err := handle().Part(t.Context(), s.ID(), e, n)
				if err != nil {
					t.Fatal(err)
				}
				equal(t, "a part of a session that isn't open", got, want)
			}
		}
		for _, r := range stored(t, handle(), s.ID())[2:] {
			if r.Version != 4 || strings.Contains(string(r.Payload), "base64") {
				t.Errorf("stored %s at version %d, want version 4 without bytes", r.Payload, r.Version)
			}
		}

		for _, index := range []int{-1, 5} {
			_, err := s.Part(t.Context(), added[0].ID, index)
			refused(t, "Part", err, nil, s.ID(), "5 parts")
		}
		_, err := s.Part(t.Context(), "z", 0)
		refused(t, "Part of an unknown entry", err, session.ErrUnknownEntry, s.ID())
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = s.Part(ctx, added[0].ID, 1)
		refused(t, "Part with a context that is done", err, context.Canceled)
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, session.ErrMissingBytes) {
			t.Errorf("Part = %v, want no error that says the bytes are missing", err)
		}
	})
}

func TestAPartSharesNoMemory(t *testing.T) {
	s := create(t, inMemory())
	data := []byte("a sound")
	e := add(t, s, showing(protocol.InputAudio{Data: data, Format: protocol.AudioFormatWAV}))[0]
	older, _ := openVersion1(t, inMemory(), showing(clip("a sound")))
	clear(data)
	for s, id := range map[*session.Session]string{s: e.ID, older: "e1"} {
		for range 2 {
			part, err := s.Part(t.Context(), id, 0)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, "the clip", part, protocol.ContentPart(clip("a sound")))
			clear(part.(protocol.InputAudio).Data)
		}
	}
}

func TestABlobIsNamedBySessionEntryAndPart(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	entries := add(t, s, showing(image("a"), clip("b")), showing(clip("c")))
	forked := fork(t, s, sessions, entries[0].ID)
	want := []string{partKey(s.ID(), entries[0], 0), partKey(s.ID(), entries[0], 1), partKey(s.ID(), entries[1], 0), partKey(forked.ID(), entries[0], 0), partKey(forked.ID(), entries[0], 1)}
	slices.Sort(want)
	equal(t, "keys", blobs.keys(), want)
	body, err := sessions.Blobs.Open(t.Context(), partKey(s.ID(), entries[0], 0))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(body); err != nil || string(got) != "a" {
		t.Errorf("the image's blob holds %q, %v; want its bytes", got, err)
	}
}

func TestTheDeepestChildStoresMedia(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		family := []*session.Session{s}
		for range 12 {
			s = startChild(t, s, "c1")
			family = append(family, s)
		}
		entries := make([]session.Entry, len(family))
		for i, s := range family {
			entries[i] = add(t, s, showing(clip(s.ID())))[0]
		}
		for i, s := range family {
			equal(t, "the clip", wholeData(t, s, entries[i]), session.Data(showing(clip(s.ID()))))
		}
		if err := handle().Delete(t.Context(), family[1].ID()); err != nil {
			t.Fatal(err)
		}
		equal(t, "the parent's clip", wholeData(t, family[0], entries[0]), session.Data(showing(clip(family[0].ID()))))
		for i, s := range family[1:] {
			_, err := s.Part(t.Context(), entries[i+1].ID, 0)
			refused(t, "a deleted session's clip", err, store.ErrNotFound)
			refused(t, "a deleted session's clip", err, session.ErrMissingBytes)
		}
	})
}

func version2(t *testing.T, id, parent string, data session.Item) store.Record {
	t.Helper()
	r := version1(t, id, parent, data)
	r.Version = 2
	return r
}

func TestInlineMediaOfEarlierVersionsIsRead(t *testing.T) {
	given := showing(protocol.InputText{Text: "look"}, image("a picture"), clip("a sound"))
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		write(t, handle(), record("session/header", 1, `{}`), version1(t, "a", "", given), version2(t, "b", "a", given))
		s := open(t, handle(), handWritten)
		for _, e := range s.Branch() {
			equal(t, "held", e.Data, session.Data(given))
			equal(t, "whole", wholeData(t, s, e), session.Data(given))
		}
		newer := add(t, s, given)[0]
		equal(t, "stored since", newer.Data, keptApart(given))

		forked := fork(t, s, handle(), newer.ID)
		for what, f := range map[string]*session.Session{
			"forked": forked, "reopened": open(t, handle(), forked.ID()), "a fork of the fork": fork(t, open(t, handle(), forked.ID()), handle(), newer.ID),
		} {
			branch := f.Branch()
			if len(branch) != 3 {
				t.Fatalf("%s holds %d entries, want 3", what, len(branch))
			}
			for _, e := range branch {
				equal(t, what, e.Data, keptApart(given))
				equal(t, what+", whole", wholeData(t, f, e), session.Data(given))
			}
		}
		for _, r := range stored(t, handle(), forked.ID())[1:] {
			if r.Version != 4 || strings.Contains(string(r.Payload), "base64") {
				t.Errorf("the fork stored %s at version %d, want version 4 without bytes", r.Payload, r.Version)
			}
		}
		equal(t, "the parent", s.Branch()[0].Data, session.Data(given))
	})
}

func TestAnOlderOutputKeepsItsRuleOnceAForkKeepsItsImageApart(t *testing.T) {
	charge, refund := call("c1", `{"n":1}`), call("c1", `{"n":2}`)
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s, entries := openVersion1(t, handle(), item(charge), item(refund), item(charge), drawn("c1", image("seen")), suspendsUnnamed(charge, refund))
		last := entries[len(entries)-1].ID
		want := session.Stop{Suspended: []session.Suspended{{Entry: "e1", Call: charge}, {Entry: "e2", Call: refund}}}
		equal(t, "waiting", s.Waiting(), want)
		for range 2 {
			s = fork(t, s, handle(), last)
			equal(t, "waiting in the fork", s.Waiting(), want)
			s = open(t, handle(), s.ID())
			equal(t, "waiting in the fork, reopened", s.Waiting(), want)
			equal(t, "the image", wholeData(t, s, s.Branch()[3]), session.Data(drawn("c1", image("seen"))))
			if n := len(s.Branch()[3].Data.(session.Item).Blobs); n != 1 {
				t.Errorf("the output has %d blobs, want its image's", n)
			}
		}
	})
}

func TestAForkIntoAnotherStoreHasBlobsOfItsOwn(t *testing.T) {
	given := showing(image("a picture"), clip("a sound"))
	for name, stores := range map[string]func(*testing.T) (from, to session.Sessions){
		"memory to the default": func(t *testing.T) (session.Sessions, session.Sessions) {
			to := onDisk(t, t.TempDir())
			to.ScratchDir = t.TempDir()
			return inMemory(), to
		},
		"the default to memory": func(t *testing.T) (session.Sessions, session.Sessions) {
			from := onDisk(t, t.TempDir())
			from.ScratchDir = t.TempDir()
			return from, inMemory()
		},
		"the same store": func(*testing.T) (session.Sessions, session.Sessions) {
			s := inMemory()
			return s, s
		},
	} {
		t.Run(name, func(t *testing.T) {
			from, to := stores(t)
			s := create(t, from)
			kept := add(t, s, given)[0]
			add(t, s, showing(clip("left behind")))
			forked := fork(t, s, to, kept.ID)
			again := fork(t, forked, to, kept.ID)
			if err := from.Delete(t.Context(), s.ID()); err != nil {
				t.Fatal(err)
			}
			equal(t, "the fork's", wholeData(t, open(t, to, forked.ID()), kept), session.Data(given))
			if err := to.Delete(t.Context(), forked.ID()); err != nil {
				t.Fatal(err)
			}
			equal(t, "the fork's fork's", wholeData(t, open(t, to, again.ID()), kept), session.Data(given))
		})
	}
}

func TestAForkCopiesWhatCannotBeKeptApart(t *testing.T) {
	sessions, blobs := watched()
	broken := showing(protocol.InputImage{ImageURL: "data:image/png;base64,*"}, image("fine"))
	old, _ := openVersion1(t, sessions, broken)
	forked := open(t, sessions, fork(t, old, sessions, "e1").ID())
	equal(t, "an older image that can't be read", wholeData(t, forked, forked.Branch()[0]), session.Data(broken))
	equal(t, "blobs", len(blobs.keys()), 1)

	s := create(t, sessions)
	e := add(t, s, showing(image("lost"), image("kept")))[0]
	if err := blobs.Delete(t.Context(), partKey(s.ID(), e, 0)); err != nil {
		t.Fatal(err)
	}
	forked = fork(t, s, sessions, e.ID)
	_, err := forked.Part(t.Context(), e.ID, 0)
	refused(t, "the missing image", err, store.ErrNotFound, forked.ID(), e.ID)
	refused(t, "the missing image", err, session.ErrMissingBytes, forked.ID(), e.ID)
	if got, err := forked.Part(t.Context(), e.ID, 1); err != nil || got != protocol.ContentPart(image("kept")) {
		t.Errorf("the other image = %v, %v", got, err)
	}
}

type failsStreams struct {
	store.Streams
	fail   error
	stores bool
	ending func()
}

func (f *failsStreams) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	if f.fail == nil || len(records) == 0 {
		return f.Streams.Append(ctx, stream, at, records...)
	}
	if f.ending != nil {
		f.ending()
	}
	if f.stores {
		if _, err := f.Streams.Append(ctx, stream, at, records...); err != nil {
			return 0, err
		}
	}
	return 0, f.fail
}

func TestAFailedAppendKeepsItsBlobsOnlyWhenItMayBeStored(t *testing.T) {
	pictures := showing(image("one"), clip("two"), image("three"))
	for name, c := range map[string]struct {
		fail    error
		stores  bool
		failPut int
		cancels bool
		ends    bool
		match   error
		left    int
	}{
		"a conflict":                              {fail: store.ErrConflict, match: store.ErrConflict},
		"a conflict, and its context ended":       {fail: store.ErrConflict, ends: true, match: store.ErrConflict},
		"an unknown outcome, nothing stored":      {fail: errStore, match: errStore, left: 3},
		"an unknown outcome, stored all the same": {fail: errStore, stores: true, match: errStore, left: 3},
		"a blob that fails":                       {failPut: 2, match: errStore},
		"its context ends between the two stores": {cancels: true, match: context.Canceled},
	} {
		for _, method := range []string{"Append", "Fork"} {
			t.Run(name+", "+method, func(t *testing.T) {
				sessions, blobs := watched()
				streams := &failsStreams{Streams: sessions.Streams}
				sessions.Streams = streams
				s := create(t, sessions)
				from := create(t, inMemory())
				leaf := add(t, from, pictures)[0].ID
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				streams.fail, streams.stores, blobs.failPut = c.fail, c.stores, c.failPut
				if c.cancels {
					blobs.onPut = func() {
						if blobs.puts == 3 {
							cancel()
						}
					}
				}
				if c.ends {
					streams.ending = cancel
				}
				var err error
				if method == "Append" {
					_, err = s.Append(ctx, pictures)
				} else {
					_, err = from.Fork(ctx, sessions, leaf)
				}
				refused(t, method, err, c.match)
				if got := blobs.keys(); len(got) != c.left || blobs.puts == 0 {
					t.Errorf("%q are left after %d puts, want %d", got, blobs.puts, c.left)
				}
				equal(t, "held", s.Branch(), []session.Entry(nil))
				if method == "Fork" || !c.stores {
					return
				}
				again := open(t, sessions, s.ID())
				equal(t, "what was stored", wholeData(t, again, again.Branch()[0]), session.Data(pictures))
			})
		}
	}
}

func TestWhatCanBeRefusedIsBeforeAnyBlob(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	start := s.Position()
	add(t, s, text("a"))
	pictures := showing(image("one"))
	_, err := s.AppendAt(t.Context(), start, pictures)
	refused(t, "an append at another position", err, store.ErrConflict)
	_, err = s.Append(t.Context(), pictures, outputOf("c1", "z"))
	refused(t, "an append of bad data", err, nil, "entry 2 of 2")
	_, err = s.Append(t.Context(), pictures, showing(image("two"), protocol.InputImage{ImageURL: "data:image/png;base64,*"}))
	refused(t, "an append of a bad image", err, nil, "entry 2 of 2", "part 2")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = s.Append(ctx, pictures)
	refused(t, "an append with a context that is done", err, context.Canceled)
	add(t, open(t, sessions, s.ID()), text("theirs"))
	_, err = s.Append(t.Context(), pictures)
	refused(t, "an append to a stale session", err, store.ErrConflict)
	if blobs.puts != 0 {
		t.Errorf("%d blobs were put, want none", blobs.puts)
	}
}

func TestDeleteRemovesBlobsBeforeTheirStream(t *testing.T) {
	sessions, blobs := watched()
	top := create(t, sessions)
	kid := startChild(t, top, "c1")
	family := []*session.Session{top, kid, startChild(t, kid, "c1")}
	for _, s := range family {
		add(t, s, showing(image("one"), clip("two")), text("between"))
		branch := add(t, s, showing(image("on another branch")))
		move(t, s, branch[0].Parent)
	}
	sibling := create(t, sessions)
	add(t, sibling, showing(image("kept")))
	forked := fork(t, kid, sessions, kid.Branch()[0].ID)
	kept := len(blobs.keys()) - 3*len(family)

	blobs.failing = true
	refused(t, "Delete", sessions.Delete(t.Context(), top.ID()), errStore, top.ID())
	equal(t, "streams after a failure", streamNames(t, sessions), ids(append(family, sibling, forked)...))
	blobs.failing = false
	partly := sessions
	partly.Streams = &failsDelete{Streams: sessions.Streams, left: 1, deletes: func(stream string) {
		for _, key := range blobs.keys() {
			if strings.HasPrefix(key, stream+"/") {
				t.Errorf("%q is still there as its stream goes", key)
			}
		}
	}}
	refused(t, "Delete", partly.Delete(t.Context(), top.ID()), errStore)
	if n := len(blobs.keys()); n != kept+3 {
		t.Errorf("%d blobs are left when the child's stream can't be deleted, want %d", n, kept+3)
	}
	for range 2 {
		if err := sessions.Delete(t.Context(), top.ID()); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, "streams", streamNames(t, sessions), ids(sibling, forked))
	if n := len(blobs.keys()); n != kept {
		t.Errorf("%d blobs are left, want the %d of the sessions kept", n, kept)
	}
}

func TestDeleteRemovesTheBlobsOfAnUnreadableSession(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	add(t, s, showing(image("one")))
	at := s.Position()
	for _, r := range []store.Record{
		record("session/item", 3, `{"id":1,"blobs":"none"}`),
		record("session/budget", 1, `{}`),
		record("session/item", 5, `{"id":"a","blobs":[{"part":2,"later":true}]}`),
	} {
		var err error
		if at, err = sessions.Streams.Append(t.Context(), "sessions/"+s.ID(), at, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sessions.Open(t.Context(), s.ID()); err == nil {
		t.Fatal("the session is readable")
	}
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	equal(t, "streams", streamNames(t, sessions), []string{})
	equal(t, "blobs", blobs.keys(), []string{})
}

func TestDeleteTakesACorruptStream(t *testing.T) {
	dir := t.TempDir()
	sessions := onDisk(t, dir)
	blobs := &watchedBlobs{}
	sessions.Blobs = blobs
	s := create(t, sessions)
	add(t, s, showing(image("one")))
	file := filepath.Join(dir, "streams", "sessions.d", s.ID()+".jsonl")
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("not a line of it\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = sessions.Open(t.Context(), s.ID())
	refused(t, "Open", err, jsonl.ErrCorrupt)
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	equal(t, "streams", streamNames(t, sessions), []string{})
	equal(t, "blobs", blobs.keys(), []string{})
}

type failsRead struct{ store.Streams }

func (failsRead) Read(context.Context, string, store.Position) iter.Seq2[store.Stored, error] {
	return func(yield func(store.Stored, error) bool) { yield(store.Stored{}, errStore) }
}

func TestDeleteKeepsAStreamTheStoreFailsToRead(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	add(t, s, showing(image("one")))
	failing := sessions
	failing.Streams = failsRead{sessions.Streams}
	refused(t, "Delete", failing.Delete(t.Context(), s.ID()), errStore, s.ID())
	equal(t, "streams", streamNames(t, sessions), ids(s))
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	equal(t, "blobs", blobs.keys(), []string{})
}

func TestMediaWithNowhereToGo(t *testing.T) {
	t.Setenv("HOME", "")
	settings := []string{"Sessions.Blobs", "Sessions.Program", "Sessions.ScratchDir"}
	nowhere := session.Sessions{Streams: &memory.Streams{}}
	s := create(t, nowhere)
	before := add(t, s, text("a"), showing(protocol.InputImage{ImageURL: "https://example.com/a.png"}))
	_, err := s.Append(t.Context(), showing(image("one")))
	refused(t, "Append", err, nil, append(settings, s.ID())...)
	equal(t, "held", s.Branch(), before)
	equal(t, "stored", readAfter(t, nowhere, s.ID(), 0), before)

	placed := nowhere
	placed.Blobs = &memory.Blobs{}
	e := add(t, open(t, placed, s.ID()), showing(image("one")))[0]
	s = open(t, nowhere, s.ID())
	_, err = s.Part(t.Context(), e.ID, 0)
	refused(t, "Part", err, nil, settings...)
	if errors.Is(err, store.ErrNotFound) {
		t.Errorf("Part = %v, want no error that says the bytes are missing", err)
	}
	_, err = s.Fork(t.Context(), nowhere, e.ID)
	refused(t, "Fork", err, nil, settings...)
	refused(t, "Delete", nowhere.Delete(t.Context(), s.ID()), nil, settings...)
	equal(t, "left", streamNames(t, nowhere), ids(s))
	if err := placed.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
}

func TestTheDefaultBlobsAreBesideTheScratch(t *testing.T) {
	jsonltest.Open(t, t.TempDir())
	onlyStreams := func() session.Sessions { return session.Sessions{Streams: &memory.Streams{}} }
	for name, place := range map[string]func(*testing.T) (sessions session.Sessions, top, root string){
		"a home directory": func(t *testing.T) (session.Sessions, string, string) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			sessions := onlyStreams()
			sessions.Program = "lab"
			return sessions, home, filepath.Join(home, "agent", "lab")
		},
		"a ScratchDir": func(t *testing.T) (session.Sessions, string, string) {
			top := t.TempDir()
			sessions := onlyStreams()
			sessions.ScratchDir = filepath.Join(top, "scratch")
			return sessions, top, sessions.ScratchDir
		},
	} {
		t.Run(name, func(t *testing.T) {
			sessions, top, root := place(t)
			elsewhere := sessions
			elsewhere.Blobs = &memory.Blobs{}
			s := create(t, elsewhere)
			e := add(t, s, showing(clip("a sound")))[0]
			doomed := create(t, sessions)
			add(t, doomed, text("a"))

			here := open(t, sessions, s.ID())
			readAfter(t, sessions, s.ID(), 0)
			_, err := here.Part(t.Context(), e.ID, 0)
			refused(t, "Part with no directory", err, store.ErrNotFound)
			refused(t, "Part with no directory", err, session.ErrMissingBytes)
			for _, id := range []string{doomed.ID(), s.ID()} {
				if err := sessions.Delete(t.Context(), id); err != nil {
					t.Fatal(err)
				}
			}
			if n := scratchCount(t, top); n != 0 {
				t.Fatalf("%d directories were made by what stores no bytes, want none", n)
			}

			s = create(t, sessions)
			e = add(t, s, showing(clip("a sound")))[0]
			artifacts := onlyEntry(t, root)
			if want := filepath.Join(root, ".artifacts"); artifacts != want {
				t.Errorf("the blobs are in %q, want %q", artifacts, want)
			}
			hasMode(t, artifacts, 0o700)
			held := jsonltest.Open(t, artifacts).Blobs()
			body, err := held.Open(t.Context(), partKey(s.ID(), e, 0))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := io.ReadAll(body); err != nil || string(got) != "a sound" {
				t.Errorf("the blob holds %q, %v", got, err)
			}
			if err := body.Close(); err != nil {
				t.Error(err)
			}
			equal(t, "reopened", wholeData(t, open(t, sessions, s.ID()), e), session.Data(showing(clip("a sound"))))
			useScratch(t, s)
			if err := sessions.Delete(t.Context(), s.ID()); err != nil {
				t.Fatal(err)
			}
			_, err = held.Open(t.Context(), partKey(s.ID(), e, 0))
			refused(t, "the blob of a deleted session", err, store.ErrNotFound)
			if left := onlyEntry(t, root); left != artifacts {
				t.Errorf("%q is left, want the blobs' directory alone", left)
			}
		})
	}
}

func TestADefaultBlobDirectoryThatIsALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege here")
	}
	home, outside := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	lab := filepath.Join(home, "agent", "lab")
	if err := errors.Join(os.MkdirAll(lab, 0o700), os.Symlink(outside, filepath.Join(lab, ".artifacts"))); err != nil {
		t.Fatal(err)
	}
	s := create(t, session.Sessions{Streams: &memory.Streams{}, Program: "lab"})
	_, err := s.Append(t.Context(), showing(image("one")))
	refused(t, "Append", err, nil, filepath.Join(lab, ".artifacts"), "isn't a directory")
	if n := scratchCount(t, outside); n != 0 {
		t.Errorf("the linked directory holds %d entries, want none", n)
	}
	add(t, s, text("a"))
	if err := os.Chmod(lab, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(lab, ".artifacts")); err != nil {
		t.Fatal(err)
	}
	_, err = s.Append(t.Context(), showing(image("one")))
	refused(t, "Append in a directory others can read", err, nil, lab, "open to other users")
	if _, err := os.Lstat(filepath.Join(lab, ".artifacts")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the blobs' directory = %v, want none", err)
	}
}

func heap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func TestAnOpenSessionHoldsNoMedia(t *testing.T) {
	sessions := onDisk(t, t.TempDir())
	sessions.ScratchDir = t.TempDir()
	const messages, each = 8, 1 << 20
	s := create(t, sessions)
	for i := range messages {
		data := string(bytes.Repeat([]byte{byte('a' + i)}, each))
		add(t, s, showing(image(data), clip(data)))
	}
	const media = 2 * messages * each
	last, _ := s.Last()
	forked := fork(t, s, sessions, last.ID)
	for what, sessionOf := range map[string]func() *session.Session{
		"opening":         func() *session.Session { return open(t, sessions, s.ID()) },
		"opening a fork":  func() *session.Session { return open(t, sessions, forked.ID()) },
		"forking":         func() *session.Session { return fork(t, s, sessions, last.ID) },
		"appending to it": func() *session.Session { add(t, s, showing(clip(strings.Repeat("z", media)))); return s },
	} {
		before := heap()
		held := sessionOf()
		grown := heap() - before
		t.Logf("%s grew the heap by %d KiB with %d MiB of media stored", what, grown>>10, media>>20)
		if grown > media/4 {
			t.Errorf("%s grew the heap by %d MiB, want under a quarter of the %d MiB of media stored", what, grown>>20, media>>20)
		}
		runtime.KeepAlive(held)
	}
}

func TestAForkOfInlineMediaHoldsNoneOfIt(t *testing.T) {
	sessions := onDisk(t, t.TempDir())
	sessions.ScratchDir = t.TempDir()
	const media = 8 << 20
	before := heap()
	old, _ := openVersion1(t, sessions, showing(image(strings.Repeat("a", media))))
	forked := fork(t, old, sessions, "e1")
	runtime.KeepAlive(old)
	if grown := heap() - before; grown > media/4 {
		t.Errorf("the heap grew by %d MiB, want under a quarter of the %d MiB the older session held", grown>>20, media>>20)
	}
	runtime.KeepAlive(forked)
}

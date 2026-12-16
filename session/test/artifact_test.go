package session_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

func file(name, data string) session.Artifact {
	return session.Artifact{Name: name, Type: "text/markdown", Data: []byte(data)}
}

func saving(artifacts ...session.Artifact) session.Item {
	out := output("c1")
	out.Artifacts = artifacts
	return out
}

func storedOf(given session.Item) session.Item {
	given = given.Clone()
	for i, a := range given.Artifacts {
		given.Artifacts[i].Size, given.Artifacts[i].Data = int64(len(a.Data)), nil
	}
	return given
}

func artifactKey(id, entry string, index int) string {
	return fmt.Sprintf("sessions/%s/%s/artifact-%d", id, entry, index)
}

func readAll(t *testing.T, body io.ReadCloser, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	if err := errors.Join(err, body.Close()); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func versions(t *testing.T, s *session.Session) []string {
	t.Helper()
	var all []string
	for _, v := range session.Artifacts(s.Branch()) {
		body, err := s.OpenArtifact(t.Context(), v.Entry, v.Index)
		data := readAll(t, body, err)
		if v.Size != int64(len(data)) {
			t.Errorf("%+v has the size %d, want that of %q", v, v.Size, data)
		}
		all = append(all, fmt.Sprintf("%s %d: %s", v.Name, v.Version, data))
	}
	return all
}

func TestArtifactsAreKeptApartFromTheirEntry(t *testing.T) {
	given := saving(
		session.Artifact{Name: "Report é.md", Type: `Text/Markdown; charset="utf-8"; variant=GFM`, Data: []byte("# Report")},
		session.Artifact{Name: "page.html", Type: "application/vnd.ant.html+v2", Data: []byte("<p>")},
		session.Artifact{Name: "empty", Type: "text/plain", Data: []byte{}},
	)
	given.Item = protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{image("drawn"), protocol.InputText{Text: "saved"}}}
	want := []string{"# Report", "<p>", ""}
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		called := add(t, s, item(call("c1", "{}")))[0]
		given := given.Clone()
		given.Answers = called.ID
		added := add(t, s, given)[0]
		equal(t, "what was given", given.Artifacts[0].Data, []byte("# Report"))
		last, _ := s.Last()
		again := open(t, handle(), s.ID())
		for what, e := range map[string]session.Entry{
			"appended": added, "held": s.Branch()[1], "last": last, "reopened": again.Branch()[1], "read": readAfter(t, handle(), s.ID(), called.Position)[0],
		} {
			equal(t, what, e.Data, session.Data(storedOf(keptApart(given).(session.Item))))
			for i, data := range want {
				body, err := handle().OpenArtifact(t.Context(), s.ID(), e, i)
				equal(t, what+", opened with no open session", readAll(t, body, err), data)
				body, err = again.OpenArtifact(t.Context(), e.ID, i)
				equal(t, what+", opened", readAll(t, body, err), data)
			}
		}
		equal(t, "the listing", session.Artifacts(s.Branch()), []session.ArtifactVersion{
			{Entry: added.ID, Index: 0, Name: "Report é.md", Version: 1, Type: `Text/Markdown; charset="utf-8"; variant=GFM`, Size: 8, SavedBy: protocol.RoleAssistant},
			{Entry: added.ID, Index: 1, Name: "page.html", Version: 1, Type: "application/vnd.ant.html+v2", Size: 3, SavedBy: protocol.RoleAssistant},
			{Entry: added.ID, Index: 2, Name: "empty", Version: 1, Type: "text/plain", SavedBy: protocol.RoleAssistant},
		})
		r := stored(t, handle(), s.ID())[2]
		if shape := `"artifacts":[{"name":"Report é.md","type":"Text/Markdown; charset=\"utf-8\"; variant=GFM","size":8},{"name":"page.html","type":"application/vnd.ant.html+v2","size":3},{"name":"empty","type":"text/plain","size":0}]`; r.Version != 6 || !strings.Contains(string(r.Payload), shape) || strings.Contains(string(r.Payload), "# Report") || strings.Contains(string(r.Payload), "saved_by") {
			t.Errorf("stored %s at version %d, want version 6 with %s", r.Payload, r.Version, shape)
		}

		for _, index := range []int{-1, 3} {
			_, err := s.OpenArtifact(t.Context(), added.ID, index)
			refused(t, "OpenArtifact", err, nil, s.ID(), "3 artifacts")
		}
		_, err := s.OpenArtifact(t.Context(), "z", 0)
		refused(t, "OpenArtifact of an unknown entry", err, session.ErrUnknownEntry, s.ID())
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = s.OpenArtifact(ctx, added.ID, 0)
		refused(t, "OpenArtifact with a context that is done", err, context.Canceled)
		if errors.Is(err, session.ErrMissingBytes) {
			t.Errorf("OpenArtifact = %v, want no error that says the bytes are missing", err)
		}
	})
}

func TestEachBranchAndForkNumbersItsOwnVersions(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		equal(t, "an empty branch", session.Artifacts(s.Branch()), []session.ArtifactVersion(nil))
		shared := add(t, s, saving(file("a", "one"), file("b", "other"), file("a", "two")), text("between"), session.Begin{})
		common := []string{"a 1: one", "b 1: other", "a 2: two"}
		left := add(t, s, saving(file("a", "left"), file("A", "capital")))[0]
		equal(t, "the first branch", versions(t, s), append(common[:3:3], "a 3: left", "A 1: capital"))

		at := shared[len(shared)-1].ID
		move(t, s, at)
		add(t, s, saving(file("a", "right")), saving(file("a", "right again")))
		right := append(common[:3:3], "a 3: right", "a 4: right again")
		equal(t, "another branch", versions(t, s), right)
		equal(t, "another branch, reopened", versions(t, open(t, handle(), s.ID())), right)

		forked := fork(t, s, handle(), at)
		equal(t, "a fork", versions(t, forked), common)
		add(t, forked, saving(file("a", "forked"), file("b", "forked")))
		equal(t, "a fork that went on", versions(t, open(t, handle(), forked.ID())), append(common[:3:3], "a 3: forked", "b 2: forked"))
		equal(t, "the branch it left", versions(t, s), right)
		again := fork(t, forked, handle(), at)

		move(t, s, left.ID)
		equal(t, "the first branch again", versions(t, s), append(common[:3:3], "a 3: left", "A 1: capital"))
		for _, gone := range []*session.Session{s, forked} {
			if err := handle().Delete(t.Context(), gone.ID()); err != nil {
				t.Fatal(err)
			}
		}
		equal(t, "a fork of the fork, once both are deleted", versions(t, again), common)
	})
}

func savedBy(role protocol.Role, artifacts ...session.Artifact) session.Item {
	out := saving(artifacts...)
	out.SavedBy = role
	return out
}

func roles(branch []session.Entry) []string {
	var all []string
	for _, v := range session.Artifacts(branch) {
		all = append(all, fmt.Sprintf("%s %d: %s", v.Name, v.Version, v.SavedBy))
	}
	return all
}

func TestAVersionKeepsTheRoleThatSavedIt(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		given := []session.Item{
			saving(file("a", "a tool's")),
			savedBy(protocol.RoleUser, file("a", "a person's"), file("b", "a person's")),
			savedBy(protocol.RoleAssistant, file("a", "a tool's, said so")),
		}
		added := add(t, s, given[0], given[1])
		added = append(added, add(t, s, given[2])...)
		want := []string{"a 1: assistant", "a 2: user", "b 1: user", "a 3: assistant"}
		forked := fork(t, s, handle(), added[2].ID)
		for what, held := range map[string][]session.Entry{
			"appended": added, "held": s.Branch(), "reopened": open(t, handle(), s.ID()).Branch(), "read": readAfter(t, handle(), s.ID(), 0),
			"forked": forked.Branch(), "the fork reopened": open(t, handle(), forked.ID()).Branch(),
			"a fork of the fork": fork(t, forked, handle(), added[2].ID).Branch(),
		} {
			equal(t, what, roles(held), want)
			for i, e := range held {
				equal(t, what, e.Data, session.Data(storedOf(given[i])))
			}
		}
	})
}

func TestArtifactsOfEarlierVersionsAreReadAsTheAssistants(t *testing.T) {
	for version := 3; version <= 5; version++ {
		t.Run(fmt.Sprintf("version %d", version), func(t *testing.T) {
			sessions := inMemory()
			write(t, sessions, record("session/header", 1, `{}`), record("session/item", version,
				`{"id":"a","time":"2026-07-01T12:00:00Z","item":{"type":"function_call_output","call_id":"c1","output":"{\"ok\":true}"},"artifacts":[{"name":"a","type":"text/markdown","size":3}]}`))
			s := open(t, sessions, handWritten)
			equal(t, "the output", s.Branch()[0].Data, session.Data(storedOf(saving(file("a", "old")))))
			add(t, s, savedBy(protocol.RoleUser, file("a", "new")))
			last, _ := s.Last()
			want := []string{"a 1: assistant", "a 2: user"}
			equal(t, "held", roles(s.Branch()), want)
			equal(t, "a fork", roles(fork(t, s, sessions, last.ID).Branch()), want)
		})
	}
}

func TestAnArtifactsNameAndType(t *testing.T) {
	const badName, badType, badControl = "isn't a plain file name", "isn't a media type", "has a control character"
	cases := map[string]struct{ name, kind, says string }{
		"a plain name":                  {name: "report.md"},
		"a name that starts with a dot": {name: "..."},
		"the longest name":              {name: strings.Repeat("é", 127) + "a"},
		"no name":                       {name: "", says: badName},
		"a directory":                   {name: ".", says: badName},
		"the directory above":           {name: "..", says: badName},
		"a path":                        {name: "a/b", says: badName},
		"a backslash":                   {name: `a\b`, says: badName},
		"a line break":                  {name: "a\nb", says: badName},
		"a C1 control":                  {name: "a\u0085b", says: badName},
		"a name too long":               {name: strings.Repeat("é", 128), says: badName},
		"a name that isn't UTF-8":       {name: "a\xff", says: badName},
		"a vendor type":                 {name: "a", kind: "application/vnd.ant.react"},
		"a type with parameters":        {name: "a", kind: "Text/HTML; Charset=UTF-8"},
		"a type of one word":            {name: "a", kind: "text", says: badType},
		"no subtype":                    {name: "a", kind: "text/", says: badType},
		"a broken parameter":            {name: "a", kind: "text/plain; charset", says: badType},
		"two slashes":                   {name: "a", kind: "text/plain/more", says: badType},
		"a type that isn't UTF-8":       {name: "a", kind: "text/plain; a=\"\xff\"", says: badType},
		"a quoted parameter":            {name: "a", kind: `text/plain;title="é \" one"  ; charset=utf-8`},
		"a line break in a type":        {name: "a", kind: "text/plain;\r\n charset=utf-8", says: badControl},
		"a tab in a type":               {name: "a", kind: "text/plain;\tcharset=utf-8", says: badControl},
		"a line break after a type":     {name: "a", kind: "text/plain\n", says: badControl},
		"a C1 control in a type":        {name: "a", kind: "text/plain; a=\"\u0085\"", says: badControl},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if c.kind == "" {
				c.kind = "text/plain"
			}
			a := session.Artifact{Name: c.name, Type: c.kind, Data: []byte("data")}
			sessions, blobs := watched()
			s := create(t, sessions)
			entries, err := s.Append(t.Context(), saving(file("fine", "data"), a))
			if c.says != "" {
				refused(t, "Validate", a.Validate(), nil, c.says)
				refused(t, "Append", err, nil, "entry 1 of 1")
				equal(t, "held", s.Branch(), []session.Entry(nil))
				equal(t, "puts", blobs.puts, 0)
				return
			}
			if err := errors.Join(err, a.Validate()); err != nil {
				t.Fatal(err)
			}
			equal(t, "stored", entries[0].Data, session.Data(storedOf(saving(file("fine", "data"), a))))
		})
	}
	sessions, _ := watched()
	_, err := create(t, sessions).Append(t.Context(), saving(file("fine", "data"), session.Artifact{Name: "report.md", Data: []byte("data")}))
	refused(t, "an artifact with no type", err, nil, "artifact 2", badType)
}

func TestWhatAnAppendRefusesOfArtifacts(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	kept := add(t, s, saving(file("a", "one")))[0]
	puts := blobs.puts
	given := []session.Artifact{file("a", "two")}
	message, called := text("a"), item(call("c1", "{}"))
	message.Artifacts, called.Artifacts = given, given
	saidOfNone, saidOfMessage := savedBy(protocol.RoleUser), text("a")
	saidOfMessage.SavedBy = protocol.RoleUser
	sized := file("b", "two")
	sized.Size = 3
	for what, c := range map[string]struct {
		data session.Data
		says string
	}{
		"artifacts of a message":       {message, "isn't a function call output"},
		"artifacts of a call":          {called, "isn't a function call output"},
		"a stored entry's item":        {kept.Data, "artifact 1: it has a Size"},
		"a Size beside the Data":       {saving(file("a", "two"), sized), "artifact 2: it has a Size"},
		"a role that saves nothing":    {savedBy(protocol.RoleSystem, file("a", "two")), `the role "system"`},
		"a role in another case":       {savedBy("User", file("a", "two")), `the role "User"`},
		"a role with no artifact":      {saidOfNone, "with no artifacts"},
		"the default with no artifact": {savedBy(protocol.RoleAssistant), "with no artifacts"},
		"a role of a message":          {saidOfMessage, "with no artifacts"},
		"a batch another entry spoils": {saving(file("a", "two")), "entry 3 of 3"},
	} {
		batch := []session.Data{text("b"), c.data}
		if what == "a batch another entry spoils" {
			batch = append(batch, outputOf("c1", "z"))
		}
		_, err := s.Append(t.Context(), batch...)
		refused(t, what, err, nil, c.says)
	}
	equal(t, "held", s.Branch(), []session.Entry{kept})
	equal(t, "puts", blobs.puts, puts)
}

func TestArtifactsBlobsAreStoredWithTheirEntryAndDeletedWithTheirSession(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	both := saving(file("a", "one"), file("a", "two"))
	both.Item = protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{image("drawn")}}
	e := add(t, s, both)[0]
	keys := func(id string) []string {
		return []string{artifactKey(id, e.ID, 0), artifactKey(id, e.ID, 1), partKey(id, e, 0)}
	}
	equal(t, "keys", blobs.keys(), keys(s.ID()))

	blobs.failPut = blobs.puts + 3
	_, err := s.Append(t.Context(), both)
	refused(t, "an append whose second artifact fails", err, errStore)
	equal(t, "keys once it failed", blobs.keys(), keys(s.ID()))

	streams := sessions.Streams
	sessions.Streams = &failsStreams{Streams: streams, fail: store.ErrConflict}
	_, err = open(t, sessions, s.ID()).Append(t.Context(), both)
	refused(t, "an append that conflicts", err, store.ErrConflict)
	equal(t, "keys once it conflicted", blobs.keys(), keys(s.ID()))
	sessions.Streams = streams

	forked := fork(t, s, sessions, e.ID)
	want := slices.Concat(keys(s.ID()), keys(forked.ID()))
	slices.Sort(want)
	equal(t, "keys with a fork", blobs.keys(), want)
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	equal(t, "keys once the session is deleted", blobs.keys(), keys(forked.ID()))
}

func TestAMissingArtifactStopsNothingElse(t *testing.T) {
	sessions, blobs := watched()
	s := create(t, sessions)
	e := add(t, s, saving(file("a", "lost"), file("a", "kept")))[0]
	if err := blobs.Delete(t.Context(), artifactKey(s.ID(), e.ID, 0)); err != nil {
		t.Fatal(err)
	}
	for what, held := range map[string]*session.Session{"the session": s, "reopened": open(t, sessions, s.ID()), "a fork": fork(t, s, sessions, e.ID)} {
		_, err := held.OpenArtifact(t.Context(), e.ID, 0)
		refused(t, what, err, session.ErrMissingBytes, held.ID(), e.ID)
		refused(t, what, err, store.ErrNotFound)
		body, err := held.OpenArtifact(t.Context(), e.ID, 1)
		equal(t, what+"'s other version", readAll(t, body, err), "kept")
		listed := session.Artifacts(held.Branch())
		if len(listed) != 2 || listed[0].Version != 1 || listed[0].Size != 4 || listed[1].Version != 2 {
			t.Errorf("%s lists %+v, want both versions", what, listed)
		}
	}
	for id, err := range sessions.List(t.Context(), "") {
		if err := errors.Join(err, sessions.Delete(t.Context(), id)); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, "blobs", blobs.keys(), []string{})
}

func TestArtifactsWithNowhereToGo(t *testing.T) {
	t.Setenv("HOME", "")
	s := create(t, session.Sessions{Streams: &memory.Streams{}})
	before := add(t, s, item(call("c1", "{}")), output("c1"))
	for what, a := range map[string]session.Artifact{"an artifact": file("a", "one"), "an empty artifact": file("a", "")} {
		_, err := s.Append(t.Context(), saving(a))
		refused(t, what, err, nil, "Sessions.Blobs", "Sessions.Program", "Sessions.ScratchDir", s.ID())
	}
	equal(t, "held", s.Branch(), before)
}

func TestAnOpenSessionHoldsNoArtifact(t *testing.T) {
	sessions := onDisk(t, t.TempDir())
	sessions.ScratchDir = t.TempDir()
	const outputs, each = 8, 2 << 20
	s := create(t, sessions)
	save := func(s *session.Session, size int) {
		add(t, s, saving(session.Artifact{Name: "a", Type: "text/plain", Data: bytes.Repeat([]byte("a"), size)}))
	}
	for range outputs {
		save(s, each)
	}
	last, _ := s.Last()
	for what, sessionOf := range map[string]func() *session.Session{
		"opening":         func() *session.Session { return open(t, sessions, s.ID()) },
		"forking":         func() *session.Session { return fork(t, s, sessions, last.ID) },
		"appending to it": func() *session.Session { save(s, outputs*each); return s },
	} {
		before := heap()
		held := sessionOf()
		grown := heap() - before
		t.Logf("%s grew the heap by %d KiB with %d MiB of artifacts stored", what, grown>>10, outputs*each>>20)
		if grown > outputs*each/4 {
			t.Errorf("%s grew the heap by %d MiB, want it to hold none of the %d MiB of artifacts", what, grown>>20, outputs*each>>20)
		}
		runtime.KeepAlive(held)
	}
}

package toolkit_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const mostSaved = 32 << 20

func (f *fixture) saves(t *testing.T, a args) tool.Artifact {
	t.Helper()
	res, err := f.call(t.Context(), t, "save_artifact", a)
	if err != nil || len(res.Artifacts) != 1 || len(res.Parts) != 0 {
		t.Fatalf("save_artifact %v returned %d artifacts and the parts %v, %v, want one artifact alone", a, len(res.Artifacts), res.Parts, err)
	}
	return res.Artifacts[0]
}

func (f *fixture) gives(t *testing.T, steps []step, want ...string) {
	t.Helper()
	outputs, result := f.answer(t, nil, steps...)
	if len(outputs) != len(want) || len(result.Pending) != 0 {
		t.Fatalf("the answer gave %q and %d pending, want %d outputs", outputs, len(result.Pending), len(want))
	}
	for i, w := range want {
		if outputs[i] != w {
			t.Errorf("output %d = %q, want %q", i, outputs[i], w)
		}
	}
}

func cant(format string, a ...any) string {
	raw, err := json.Marshal(map[string]string{"error": fmt.Sprintf(format, a...)})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func sized(t *testing.T, path string, size int64) {
	t.Helper()
	put(t, path, "start")
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) sweep(t *testing.T) {
	t.Helper()
	if err := os.RemoveAll(f.space.Name()); err != nil {
		t.Fatal(err)
	}
	space, err := f.session.Scratch()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = space.Close() })
	f.space = space
	only(t, space.Name())
}

func TestAModelWorksOnAnArtifactOverSeveralTurns(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	f.gives(t, []step{
		{"fs_write", args{"path": "report.md", "content": "draft"}},
		{"save_artifact", args{"path": "report.md"}},
		{"fs_edit", args{"path": "report.md", "old": "draft", "new": "second"}},
		{"save_artifact", args{"path": "report.md"}},
	},
		"created report.md, 5 bytes", "[artifact report.md saved as version 1, text/markdown, 5 bytes]",
		"replaced 1 occurrence in report.md", "[artifact report.md saved as version 2, text/markdown, 6 bytes]")
	f.sweep(t)
	f.gives(t, []step{
		{"restore_artifact", args{"name": "report.md"}},
		{"fs_read", args{"path": "report.md"}},
		{"restore_artifact", args{"name": "report.md", "version": 1}},
		{"fs_edit", args{"path": "report.md", "old": "draft", "new": "third"}},
		{"save_artifact", args{"path": "report.md"}},
	},
		"restored version 2 of 2 to report.md, 6 bytes", "second",
		"restored version 1 of 2 to report.md, 5 bytes, replacing the file that was there",
		"replaced 1 occurrence in report.md", "[artifact report.md saved as version 3, text/markdown, 5 bytes]")
	holds(t, f.path("report.md"), "third")

	fork, err := f.session.Fork(t.Context(), f.sessions, f.session.Branch()[len(f.session.Branch())-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	parent := f.space
	f.session = fork
	if f.space, err = fork.Scratch(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.space.Close() })
	only(t, f.space.Name())
	f.gives(t, []step{
		{"restore_artifact", args{"name": "report.md", "version": 2}},
		{"save_artifact", args{"path": "report.md"}},
	}, "restored version 2 of 3 to report.md, 6 bytes", "[artifact report.md saved as version 4, text/markdown, 6 bytes]")
	holds(t, f.path("report.md"), "second")
	holds(t, filepath.Join(parent.Name(), "report.md"), "third")
}

func TestWrongNamesAndVersions(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("file"), "one")
	save := func(name string) step { return step{"save_artifact", args{"path": "file", "name": name}} }
	restore := func(name string, version int) step {
		return step{"restore_artifact", args{"name": name, "version": version}}
	}
	f.gives(t, []step{{"restore_artifact", args{"name": "a"}}}, cant("can't restore a: no artifact has been saved in this session"))
	if _, err := f.call(t.Context(), t, "save_artifact", args{"path": "file"}); err != nil {
		t.Fatal(err)
	}
	outputs, _ := f.answer(t, nil, save("a.md"), save("b.md"), save("a.md"), save("A.md"),
		restore("c.md", 1), restore("a.md", 3), restore("b.md", 2), step{"restore_artifact", args{"name": "a.md", "version": 0}}, restore("", 1))
	for i, want := range []string{
		cant(`can't restore c.md: there is no artifact of that name; there are "A.md", "a.md", "b.md"`),
		cant("can't restore a.md: it has no version 3; its versions are 1 to 2"),
		cant("can't restore b.md: it has no version 2, only version 1"),
		cant("the arguments of restore_artifact are wrong: version is less than 1, the first version; omit it for the newest"),
		cant("the arguments of restore_artifact are wrong: name is missing"),
	} {
		if got := outputs[4+i]; got != want {
			t.Errorf("output %d = %q, want %q", 4+i, got, want)
		}
	}
	only(t, f.space.Name(), "file")

	var many []step
	var names []string
	for i := range 21 {
		many = append(many, save(fmt.Sprintf("n%d", i)))
		names = append([]string{fmt.Sprintf(`"n%d"`, i)}, names...)
	}
	outputs, _ = f.answer(t, nil, append(many, restore("c.md", 1))...)
	if want := cant("can't restore c.md: there is no artifact of that name; of the 24 there are, the last 20 saved are %s", strings.Join(names[:20], ", ")); outputs[21] != want {
		t.Errorf("many names = %q, want %q", outputs[21], want)
	}
}

func TestSaveHoldsToThePermissions(t *testing.T) {
	f, project, file := restricted(t)
	outside := put(t, filepath.Join(dir(t), "notes.md"), "open")
	if got := f.saves(t, args{"path": outside}); string(got.Data) != "open" || got.Name != "notes.md" {
		t.Errorf("a file outside = %+v, want it saved as fs_read reads it", got)
	}
	put(t, filepath.Join(f.home, ".ssh", "id"), secret)
	for path, reason := range map[string]string{
		file: "the host restricts it", link(t, file, f.path("link")): "the host restricts it", "~/.ssh/id": "credentials",
		filepath.Join(f.home, "agent", "other"): "other sessions", "/proc/self/environ": "running programs", project: "is a directory", "none": "doesn't exist",
	} {
		f.refused(t, "save_artifact", args{"path": path}, reason)
		if _, err := f.run(t, "save_artifact", args{"path": path}); strings.Contains(err.Error(), "may write") {
			t.Errorf("saving %s: %q speaks of writing, and the call reads", path, err)
		}
	}
	f.refused(t, "save_artifact", args{}, "path is missing")
}

func TestTheMostThatSaveTakes(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	sized(t, f.path("most"), mostSaved)
	sized(t, f.path("over"), mostSaved+1)
	sized(t, f.path("huge"), 1<<40)
	put(t, f.path("empty"), "")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := f.saves(t, args{"path": "most"})
	runtime.ReadMemStats(&after)
	if len(got.Data) != mostSaved || string(got.Data[:5]) != "start" {
		t.Errorf("the largest file saved %d bytes, want %d", len(got.Data), mostSaved)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > mostSaved*5/4 {
		t.Errorf("saving %d bytes allocated %d, want one copy", mostSaved, used)
	}
	f.refused(t, "save_artifact", args{"path": "over"}, "33554433 bytes", "33554432 (32 MiB)")
	f.refused(t, "save_artifact", args{"path": "huge"}, "1099511627776 bytes", "33554432 (32 MiB)")
	if got := f.saves(t, args{"path": "empty"}); len(got.Data) != 0 || got.Type != "text/plain" {
		t.Errorf("an empty file = %+v", got)
	}
}

func TestTheNameAndTypeOfASavedFile(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	const png = "\x89PNG\r\n\x1a\n"
	for _, c := range []struct{ path, content, name, kind, wantName, wantKind string }{
		{path: "dir/report.md", content: "# A", wantName: "report.md", wantKind: "text/markdown"},
		{path: "REPORT.MD", content: png, wantName: "REPORT.MD", wantKind: "text/markdown"},
		{path: "page.HTML", content: "plain", wantName: "page.HTML", wantKind: "text/html"},
		{path: "data.json", content: "{}", wantName: "data.json", wantKind: "application/json"},
		{path: "data.yml", content: "a: 1", wantName: "data.yml", wantKind: "application/yaml"},
		{path: "drawing.svg", content: "<svg/>", wantName: "drawing.svg", wantKind: "image/svg+xml"},
		{path: "main.go", content: "package main", wantName: "main.go", wantKind: "text/plain"},
		{path: "picture", content: png, wantName: "picture", wantKind: "image/png"},
		{path: "picture.unknown", content: png, wantName: "picture.unknown", wantKind: "image/png"},
		{path: "binary", content: "\x00\x01\x02", wantName: "binary", wantKind: "application/octet-stream"},
		{path: "draft", content: "<html>", name: "final.md", wantName: "final.md", wantKind: "text/html"},
		{path: "draft.md", content: "x", name: "page", kind: "Text/X-Own; charset=utf-8", wantName: "page", wantKind: "Text/X-Own; charset=utf-8"},
	} {
		put(t, f.path(c.path), c.content)
		a := args{"path": c.path, "name": c.name, "media_type": c.kind}
		if got := f.saves(t, a); got.Name != c.wantName || got.Type != c.wantKind || string(got.Data) != c.content {
			t.Errorf("%v saved %q as %s, holding %q, want %q as %s", a, got.Name, got.Type, got.Data, c.wantName, c.wantKind)
		}
	}
	link(t, "draft.md", f.path("latest"))
	if got := f.saves(t, args{"path": "latest"}); got.Name != "latest" || string(got.Data) != "x" {
		t.Errorf("a link saved %+v, want the name it was given and the file it leads to", got)
	}
	outputs, _ := f.answer(t, nil,
		step{"save_artifact", args{"path": "draft.md", "name": "a/b.md"}},
		step{"save_artifact", args{"path": "draft.md", "media_type": "markdown"}},
		step{"save_artifact", args{"path": "draft.md", "media_type": "text/markdown;\ncharset=utf-8"}},
	)
	for i, want := range []string{"isn't a plain file name", "isn't a media type", "has a control character"} {
		if !strings.Contains(outputs[i], want) {
			t.Errorf("output %d = %q, want it to say %q", i, outputs[i], want)
		}
	}
	if held := session.Artifacts(f.session.Branch()); len(held) != 0 {
		t.Errorf("the session holds %+v, want none of the refused", held)
	}
}

func TestRestoreReplacesOnlyAFileInTheSpace(t *testing.T) {
	outside := put(t, filepath.Join(dir(t), "file"), "outside")
	f := setUp(t, toolkit.Permissions{Write: []string{filepath.Dir(outside)}})
	put(t, f.path("source"), "saved")
	names := []string{"out", "within", "dangling", "dir", "hard", "script", "~"}
	var steps []step
	for _, name := range names {
		steps = append(steps, step{"save_artifact", args{"path": "source", "name": name}})
	}
	f.answer(t, nil, steps...)
	link(t, outside, f.path("out"))
	link(t, "source", f.path("within"))
	link(t, filepath.Join(filepath.Dir(outside), "new"), f.path("dangling"))
	put(t, f.path("dir", "file"), "kept")
	put(t, f.path("script"), "#!/bin/sh")
	if err := errors.Join(os.Link(outside, f.path("hard")), os.Chmod(f.path("script"), 0o755)); err != nil {
		t.Fatal(err)
	}
	put(t, f.path("source"), "changed")
	replacing := func(name string) string {
		return "restored version 1 of 1 to " + name + ", 5 bytes, replacing the file that was there"
	}
	var restores []step
	for _, name := range names {
		restores = append(restores, step{"restore_artifact", args{"name": name}})
	}
	f.gives(t, restores,
		cant("can't restore out: %s is a link, not a regular file; move or delete it first", f.path("out")),
		cant("can't restore within: %s is a link, not a regular file; move or delete it first", f.path("within")),
		cant("can't restore dangling: %s is a link, not a regular file; move or delete it first", f.path("dangling")),
		cant("can't restore dir: %s is a directory; move or delete it first", f.path("dir")),
		replacing("hard"), replacing("script"), "restored version 1 of 1 to ~, 5 bytes")
	holds(t, outside, "outside")
	only(t, filepath.Dir(outside), "file")
	holds(t, f.path("source"), "changed")
	holds(t, f.path("dir", "file"), "kept")
	for _, name := range []string{"hard", "script", "~"} {
		holds(t, f.path(name), "saved")
	}
	if info, err := os.Stat(f.path("script")); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("the script = %v, %v, want its mode kept", info, err)
	}
	if to, err := os.Readlink(f.path("out")); err != nil || to != outside {
		t.Errorf("the link = %q, %v, want it left alone", to, err)
	}
	only(t, f.space.Name(), "dangling", "dir", "hard", "out", "script", "source", "within", "~")
}

func TestNamesThatDifferInCaseAreTwoFiles(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("a"), "lower")
	if _, err := os.Stat(f.path("A")); err == nil {
		t.Skip("the filesystem ignores case")
	}
	put(t, f.path("b"), "upper")
	f.gives(t, []step{
		{"save_artifact", args{"path": "b", "name": "A"}}, {"restore_artifact", args{"name": "A"}},
	}, "[artifact A saved as version 1, text/plain, 5 bytes]", "restored version 1 of 1 to A, 5 bytes")
	holds(t, f.path("a"), "lower")
	holds(t, f.path("A"), "upper")
}

func TestRestoreHoldsToARestrictedPlaceInTheSpace(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("closed"), secret)
	put(t, f.path("source"), "saved")
	kit, err := toolkit.New(toolkit.Permissions{Restrict: []string{f.path("closed")}})
	if err != nil {
		t.Fatal(err)
	}
	f.tools = kit.Artifacts(artifact.Types{})
	outputs, _ := f.answer(t, nil,
		step{"save_artifact", args{"path": "source", "name": "closed"}}, step{"restore_artifact", args{"name": "closed"}})
	if !strings.Contains(outputs[1], "the host restricts it") {
		t.Errorf("restoring over a restricted file gave %q", outputs[1])
	}
	holds(t, f.path("closed"), secret)
}

type shelf struct {
	versions []tool.ArtifactVersion
	open     func(name string, version int) (io.ReadCloser, error)
}

func (s shelf) List() []tool.ArtifactVersion { return s.versions }

func (s shelf) Open(_ context.Context, name string, version int) (io.ReadCloser, error) {
	return s.open(name, version)
}

func (f *fixture) restoreFrom(t *testing.T, from tool.Artifacts) error {
	t.Helper()
	for _, declared := range f.tools {
		if declared.Name == "restore_artifact" {
			_, err := declared.Run(t.Context(), tool.Call{Arguments: []byte(`{"name":"a"}`), Scratch: f.space, Artifacts: from})
			return err
		}
	}
	t.Fatal("there is no restore_artifact")
	return nil
}

func TestARestoreThatFailsLeavesTheFile(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("a"), "mine")
	body := func(from io.Reader) func(string, int) (io.ReadCloser, error) {
		return func(string, int) (io.ReadCloser, error) { return io.NopCloser(from), nil }
	}
	failing := func(err error) func(string, int) (io.ReadCloser, error) {
		return func(string, int) (io.ReadCloser, error) { return nil, err }
	}
	for name, c := range map[string]struct {
		open func(string, int) (io.ReadCloser, error)
		says string
	}{
		"bytes cut short":   {body(strings.NewReader("sav")), "isn't the size that was saved"},
		"bytes too many":    {body(strings.NewReader("saved and more")), "isn't the size that was saved"},
		"a read that fails": {body(io.MultiReader(strings.NewReader("sav"), broken{})), "the disk broke"},
		"an open store":     {failing(errors.New("the store is down")), "version 1 can't be opened: the store is down"},
		"missing bytes":     {failing(fmt.Errorf("opening: %w", tool.ErrMissingBytes)), "the bytes of version 1 are missing from the session's store"},
	} {
		t.Run(name, func(t *testing.T) {
			err := f.restoreFrom(t, shelf{[]tool.ArtifactVersion{{Name: "a", Version: 1, Type: "text/plain", Size: 5}}, c.open})
			if err == nil || !strings.HasPrefix(err.Error(), "can't restore a: ") || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the restore = %v, want it to say %q", err, c.says)
			}
			holds(t, f.path("a"), "mine")
			only(t, f.space.Name(), "a")
		})
	}
}

func TestATargetThatChangesDuringARestoreIsLeftAlone(t *testing.T) {
	outside := put(t, filepath.Join(dir(t), "file"), "outside")
	for name, c := range map[string]struct {
		starts bool
		change func(path string) error
		want   string
	}{
		"a file appears":        {false, func(path string) error { return os.WriteFile(path, []byte("another's"), 0o600) }, "another's"},
		"a file is written":     {true, func(path string) error { return os.WriteFile(path, []byte("another's"), 0o600) }, "another's"},
		"a file becomes a link": {true, func(path string) error { return errors.Join(os.Remove(path), os.Symlink(outside, path)) }, "outside"},
	} {
		t.Run(name, func(t *testing.T) {
			f := setUp(t, toolkit.Permissions{})
			if c.starts {
				put(t, f.path("a"), "mine")
			}
			err := f.restoreFrom(t, shelf{[]tool.ArtifactVersion{{Name: "a", Version: 1, Size: 5}}, func(string, int) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader("saved")), c.change(f.path("a"))
			}})
			if err == nil || !strings.Contains(err.Error(), "changed while this call ran") {
				t.Errorf("the restore = %v, want it refused", err)
			}
			holds(t, f.path("a"), c.want)
			holds(t, outside, "outside")
			only(t, f.space.Name(), "a")
		})
	}
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("the disk broke") }

func TestMissingBytesAreSaidAndTheOthersRestore(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("a"), "one")
	f.answer(t, nil, step{"save_artifact", args{"path": "a"}}, step{"save_artifact", args{"path": "a"}})
	second := session.Artifacts(f.session.Branch())[1]
	var lost []string
	if err := filepath.WalkDir(filepath.Join(f.home, "agent"), func(path string, _ os.DirEntry, err error) error {
		if strings.Contains(path, second.Entry) && strings.Contains(filepath.Base(path), "artifact-0") {
			lost = append(lost, path)
		}
		return err
	}); err != nil || len(lost) != 1 {
		t.Fatalf("the second version's bytes are at %q, %v, want one file", lost, err)
	}
	if err := os.Remove(lost[0]); err != nil {
		t.Fatal(err)
	}
	f.gives(t, []step{{"restore_artifact", args{"name": "a"}}, {"restore_artifact", args{"name": "a", "version": 1}}},
		cant("can't restore a: the bytes of version 2 are missing from the session's store, so that version can't be restored"),
		"restored version 1 of 2 to a, 3 bytes, replacing the file that was there")
}

func TestRestoreStreamsTheBytes(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	saved := shelf{[]tool.ArtifactVersion{{Name: "a", Version: 1, Size: mostSaved}}, func(string, int) (io.ReadCloser, error) {
		return io.NopCloser(io.LimitReader(endless{}, mostSaved)), nil
	}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := f.restoreFrom(t, saved); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > mostSaved/8 {
		t.Errorf("restoring %d bytes allocated %d, want them streamed", mostSaved, used)
	}
	if info, err := os.Stat(f.path("a")); err != nil || info.Size() != mostSaved {
		t.Errorf("the file = %v, %v, want %d bytes", info, err, mostSaved)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestAfterACrashASaveRunsAgainAndARestoreDoesNot(t *testing.T) {
	for name, c := range map[string]struct {
		args  args
		next  []step
		want  []string
		holds string
		saved int
	}{
		"save_artifact": {args{"path": "a"}, nil, []string{"[artifact a saved as version 2, text/plain, 6 bytes]"}, "edited", 2},
		"restore_artifact": {args{"name": "a"}, []step{{"fs_read", args{"path": "a"}}, {"restore_artifact", args{"name": "a"}}}, []string{
			cant("the call was interrupted and may have run"), "edited", "restored version 1 of 1 to a, 3 bytes, replacing the file that was there",
		}, "one", 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := setUp(t, toolkit.Permissions{})
			put(t, f.path("a"), "one")
			f.answer(t, nil, step{"save_artifact", args{"path": "a"}})
			raw, err := json.Marshal(c.args)
			if err != nil {
				t.Fatal(err)
			}
			left, err := f.session.Append(t.Context(),
				session.Begin{}, session.Item{Item: protocol.FunctionCall{CallID: "c9", Name: name, Arguments: string(raw)}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.session.Append(t.Context(), session.ToolStart{Entry: left[1].ID, Arguments: raw, RunKey: "cut off"}); err != nil {
				t.Fatal(err)
			}
			put(t, f.path("a"), "edited")

			a := agent.Agent{Client: scripted(t, c.next), Model: "scripted", MaxCalls: len(c.next) + 1, MaxReruns: 1, Trusted: []tool.Source{f.tools}}
			outputs, _ := collect(t, a.Run(t.Context(), agent.Answer{Session: f.session}))
			if !slices.Equal(outputs, c.want) {
				t.Errorf("the next answer gave %q, want %q", outputs, c.want)
			}
			holds(t, f.path("a"), c.holds)
			if held := session.Artifacts(f.session.Branch()); len(held) != c.saved {
				t.Errorf("the session holds %+v, want %d versions", held, c.saved)
			}
		})
	}
}

func TestAHostsRulesNameAnArtifact(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("a"), "one")
	outputs, result := f.answer(t, policy.Rules{
		{Tool: "save_artifact", Argument: "path", Values: []string{"closed"}, Effect: policy.Deny},
		{Tool: "restore_artifact", Argument: "name", Values: []string{"a"}, Effect: policy.Ask},
	},
		step{"save_artifact", args{"path": "./b/../closed"}},
		step{"save_artifact", args{"path": "a"}},
		step{"restore_artifact", args{"name": "a"}},
	)
	if len(outputs) != 2 || !strings.Contains(outputs[0], "error") || !strings.HasPrefix(outputs[1], "[artifact a saved") {
		t.Errorf("the calls gave %q, want the first denied", outputs)
	}
	if len(result.Pending) != 1 || result.Pending[0].Call.Name != "restore_artifact" {
		t.Errorf("pending = %+v, want the restore", result.Pending)
	}
}

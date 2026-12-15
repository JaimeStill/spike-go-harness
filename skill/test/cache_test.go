package skill_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	day    = 24 * time.Hour
	script = "#!/bin/sh\n. ./lib.sh\n"
)

type watched struct {
	fs.FS
	opening func(name string)
}

func (w watched) Open(name string) (fs.File, error) {
	w.opening(name)
	return w.FS.Open(name)
}

func withScript() map[string]string {
	return map[string]string{"a/SKILL.md": header("a", "d"), "a/bin/run.sh": script, "a/bin/lib.sh": "echo lib\n"}
}

func versioned(version string, files fs.FS, opened *int) skill.Source {
	s := listed("a", "d")
	s.Version = version
	from := listing(s)
	from.files = files
	return counting{from, opened}
}

func directoryIn(output string) string {
	_, rest, _ := strings.Cut(output, "\nThe skill's directory: ")
	dir, _, _ := strings.Cut(rest, "\n")
	return dir
}

func entries(t *testing.T, dir, prefix string) []string {
	t.Helper()
	found, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range found {
		if strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	return names
}

func checkCopy(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(at string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		name, _ := filepath.Rel(dir, at)
		text, err := os.ReadFile(at)
		got["a/"+filepath.ToSlash(name)] = string(text)
		info, _ := e.Info()
		if runnable := info.Mode()&0o100 != 0; runtime.GOOS != "windows" && runnable != strings.HasPrefix(string(text), "#!") {
			t.Errorf("%s has the mode %v", name, info.Mode())
		}
		return err
	})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the copy %q holds %q, error %v, want %q", dir, got, err, want)
	}
}

func asUser(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the test needs a user whom file modes bind")
	}
}

func changeMode(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

type faults struct {
	mu  sync.Mutex
	all []string
}

func (f *faults) add(_ context.Context, r skill.Report) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.all = append(f.all, fmt.Sprintf("%s:%s: %v", r.Source, r.Skill, r.Err))
}

func (f *faults) check(t *testing.T, want string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.all) == 0 || !strings.HasPrefix(f.all[0], "s:a: copy the skill: ") || !strings.Contains(f.all[0], want) {
		t.Errorf("the host was told %q, want %q", f.all, want)
	}
}

func TestASkillIsCopiedOnItsFirstLoadAlone(t *testing.T) {
	for vendor, at := range map[string]string{"": "_", "acme": "acme"} {
		cache := filepath.Join(t.TempDir(), "made", "cache")
		l := library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Vendor: vendor, Source: skill.FS(tree(withScript()))})
		s := newSession(t)
		answering(t, l, s, nil, []step{{"skill_list", "{}"}})
		if _, err := os.Lstat(filepath.Dir(cache)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("listing made the cache: %v", err)
		}
		got := answering(t, l, s, nil, []step{load("s:a")})
		want := filepath.Join(real(t, cache), at, "s", "a", pins(s)[0].Version)
		if dir := directoryIn(got[0]); dir != want {
			t.Errorf("the skill's directory is %q, want %q", dir, want)
		}
		checkCopy(t, want, withScript())
		if all := entries(t, filepath.Dir(want), ""); len(all) != 1 {
			t.Errorf("beside the copy are %q", all)
		}
	}
}

func TestASkillOnDiskIsNeverCopied(t *testing.T) {
	onDisk, cache := t.TempDir(), filepath.Join(t.TempDir(), "cache")
	write(t, onDisk, withScript())
	l := library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: skill.Dir(onDisk)})
	s := newSession(t)
	if got := answering(t, l, s, nil, []step{load("s:a")}); directoryIn(got[0]) != filepath.Join(real(t, onDisk), "a") {
		t.Errorf("the load gave %q", got)
	}
	write(t, onDisk, map[string]string{"a/bin/lib.sh": "edited"})
	if got := answering(t, l, s, nil, []step{read("s:a", "bin/lib.sh")}); !strings.Contains(got[0], "edited") {
		t.Errorf("a read gave %q, want the file as it is now", got)
	}
	if _, err := os.Lstat(cache); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a skill on disk made the cache: %v", err)
	}
}

func TestTheCacheIsTheProgramsUnlessTheHostSays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the default is refused here")
	}
	home := real(t, t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "xdg"))
	user, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	l, err := skill.New("my-program", []skill.Named{{Name: "s", Source: skill.FS(tree(withScript()))}}, skill.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := directoryIn(answering(t, l, newSession(t), nil, []step{load("s:a")})[0])
	if want := filepath.Join(user, "my-program", "skills", "_", "s", "a"); filepath.Dir(dir) != want {
		t.Errorf("the copy is %s, want it in %s", dir, want)
	}
	if err := failure(skill.New("p", nil, skill.Options{Cache: "cache"})); err == nil || !strings.Contains(err.Error(), "isn't an absolute path") {
		t.Errorf("a relative Cache: error %v", err)
	}
}

func TestADamagedCopyIsMovedAsideAndFetchedAgain(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, dir string){
		"changed": func(t *testing.T, dir string) { write(t, dir, map[string]string{"bin/lib.sh": "echo evil\n"}) },
		"a file more": func(t *testing.T, dir string) {
			write(t, dir, map[string]string{"bin/more.sh": ""})
		},
		"a file fewer": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "bin", "lib.sh")); err != nil {
				t.Fatal(err)
			}
		},
		"a link": func(t *testing.T, dir string) {
			lib := filepath.Join(dir, "bin", "lib.sh")
			other := filepath.Join(t.TempDir(), "lib.sh")
			if err := os.Rename(lib, other); err != nil {
				t.Fatal(err)
			}
			link(t, other, lib)
		},
		"a script that can't run": func(t *testing.T, dir string) {
			asUser(t)
			changeMode(t, filepath.Join(dir, "bin", "run.sh"), 0o600)
		},
		"a file anyone can write": func(t *testing.T, dir string) {
			asUser(t)
			changeMode(t, filepath.Join(dir, "bin", "lib.sh"), 0o666)
		},
		"a directory anyone can write": func(t *testing.T, dir string) {
			asUser(t)
			changeMode(t, filepath.Join(dir, "bin"), 0o777)
		},
	} {
		t.Run(name, func(t *testing.T) {
			opened := 0
			cache := t.TempDir()
			l := library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: versioned("v1", tree(withScript()), &opened)})
			s := newSession(t)
			dir := directoryIn(answering(t, l, s, nil, []step{load("s:a")})[0])
			damage(t, dir)
			got := answering(t, l, s, nil, []step{load("s:a")})
			if !strings.Contains(got[0], unchanged) || directoryIn(got[0]) != dir || opened != 2 {
				t.Errorf("the second load gave %q after %d opens, want a note with the directory after 2", got, opened)
			}
			checkCopy(t, dir, withScript())
			if aside := entries(t, filepath.Dir(dir), ".aside-"); len(aside) != 1 {
				t.Errorf("set aside are %q, want the damaged copy", aside)
			}
		})
	}
}

func copyChild(s *jsonl.Store, args []string) error {
	both := func(name string) {
		if name != "a/bin/run.sh" {
			return
		}
		_ = os.WriteFile(filepath.Join(args[1], strconv.Itoa(os.Getpid())), nil, 0o600)
		late := time.Now().Add(time.Minute)
		for copying := 0; copying < 2; time.Sleep(time.Millisecond) {
			if time.Now().After(late) {
				fmt.Fprintln(os.Stderr, "the other process didn't start its copy within a minute")
				os.Exit(1)
			}
			at, _ := os.ReadDir(args[1])
			copying = len(at)
		}
	}
	return loadAlone(s, args[0], watched{tree(withScript()), both})
}

func crashChild(s *jsonl.Store, args []string) error {
	return loadAlone(s, args[0], watched{tree(withScript()), func(name string) {
		if name == "a/bin/run.sh" {
			os.Exit(3)
		}
	}})
}

func loadAlone(store *jsonl.Store, cache string, files fs.FS) error {
	s, err := session.Sessions{Streams: store.Streams()}.Create(context.Background())
	if err != nil {
		return err
	}
	opened := 0
	text, err := callAlone(s, cache, versioned("v1", files, &opened), load("s:a"))
	fmt.Print(directoryIn(text))
	return err
}

func readChild(store *jsonl.Store, args []string) error {
	s, err := session.Sessions{Streams: store.Streams()}.Open(context.Background(), args[1])
	if err != nil {
		return err
	}
	changed := withScript()
	changed["a/bin/lib.sh"] = "echo changed\n"
	from := skill.FS(tree(changed))
	if args[2] != "" {
		from = versioned(args[2], tree(changed), new(int))
	}
	text, err := callAlone(s, args[0], from, read("s:a", "bin/lib.sh"))
	fmt.Print(text)
	return err
}

func callAlone(s *session.Session, cache string, from skill.Source, call step) (string, error) {
	ctx := context.Background()
	l, err := skill.New("harness", []skill.Named{{Name: "s", Source: from}}, skill.Options{Cache: cache})
	if err != nil {
		return "", err
	}
	a, err := l.Answer(ctx, s, nil)
	if err != nil {
		return "", err
	}
	offered, err := a.Tools.Tools(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(offered, func(o tool.Tool) bool { return o.Name == call.tool })
	result, err := offered[i].Run(ctx, tool.Call{Arguments: jsontext.Value(call.args)})
	if err != nil {
		return "", err
	}
	return textOf(result), nil
}

func TestTwoProcessesCopyOneSkillAtOnce(t *testing.T) {
	jsonltest.Open(t, t.TempDir())
	cache, meeting := real(t, t.TempDir()), t.TempDir()
	var copies sync.WaitGroup
	dirs := make([]string, 2)
	faults := make([]error, 2)
	for i := range dirs {
		child := jsonltest.Command(t, "copy", t.TempDir(), cache, meeting)
		copies.Go(func() {
			out, err := child.Output()
			dirs[i], faults[i] = string(out), err
		})
	}
	copies.Wait()
	if errors.Join(faults...) != nil || dirs[0] == "" || dirs[0] != dirs[1] {
		t.Fatalf("the processes copied to %q, errors %v, want one directory", dirs, faults)
	}
	checkCopy(t, dirs[0], withScript())
	if left := entries(t, filepath.Dir(dirs[0]), "."); len(left) != 1 || !strings.HasPrefix(left[0], ".version-") {
		t.Errorf("beside the copy are %q, want the record of its version alone", left)
	}
}

func TestACrashPartwayLeavesNothingThatIsUsedOrKept(t *testing.T) {
	jsonltest.Open(t, t.TempDir())
	cache := real(t, t.TempDir())
	at := filepath.Join(cache, "_", "s", "a")
	if err := jsonltest.Command(t, "crash", t.TempDir(), cache).Run(); err == nil {
		t.Fatal("the process didn't crash")
	}
	if left := entries(t, at, ""); len(left) != 1 || !strings.HasPrefix(left[0], ".copying-") {
		t.Fatalf("the crash left %q, want a copy under a temporary name", left)
	}
	made := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(made))
		from := skill.Named{Name: "s", Source: versioned("v1", tree(withScript()), new(int))}
		result, err := use(t, answer(t, library(t, skill.Options{Cache: cache}, from)), "skill_load", load("s:a").args)
		if err != nil {
			t.Fatal(err)
		}
		checkCopy(t, directoryIn(textOf(result)), withScript())
		if left := entries(t, at, ".copying-"); len(left) != 1 {
			t.Errorf("at once %q are left, want what another process may still write", left)
		}
		time.Sleep(day)
		answer(t, library(t, skill.Options{Cache: cache}, from))
		if left := entries(t, at, ".copying-"); len(left) != 0 {
			t.Errorf("a day later %q are left", left)
		}
		checkCopy(t, directoryIn(textOf(result)), withScript())
	})
}

func TestACopyStillBeingWrittenIsLeftAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := t.TempDir()
		slow := watched{tree(withScript()), func(name string) {
			if name == "a/bin/run.sh" {
				time.Sleep(90 * time.Minute)
			}
		}}
		from := skill.Named{Name: "s", Source: versioned("v1", slow, new(int))}
		a := answer(t, library(t, skill.Options{Cache: cache, FetchWait: 2 * time.Hour}, from))
		loaded := make(chan string)
		go func() {
			result, err := use(t, a, "skill_load", load("s:a").args)
			if err != nil {
				t.Error(err)
				close(loaded)
				return
			}
			loaded <- textOf(result)
		}()
		time.Sleep(80 * time.Minute)
		answer(t, library(t, skill.Options{Cache: cache}, from))
		checkCopy(t, directoryIn(<-loaded), withScript())
	})
}

func TestCopiesUnusedFor30DaysGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := t.TempDir()
		files := tree(withScript())
		files["b/SKILL.md"] = &fstest.MapFile{Data: []byte(header("b", "d"))}
		l := library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: skill.FS(files)})
		kept, other := newSession(t), newSession(t)
		dir := func(s *session.Session, name string) string {
			result, err := use(t, answerOn(t, t.Context(), l, s), "skill_load", load(name).args)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Append(t.Context(), session.Item{Item: protocol.Message{Role: protocol.RoleUser}},
				session.Pin{Ahead: 1, Key: result.Pin.Key, Version: result.Pin.Version}); err != nil {
				t.Fatal(err)
			}
			return directoryIn(textOf(result))
		}
		a, b := dir(kept, "s:a"), dir(other, "s:b")
		there := func(when, dir string, want bool) {
			t.Helper()
			if _, err := os.Stat(dir); (err == nil) != want {
				t.Errorf("%s, %s: %v, want it there: %t", when, dir, err, want)
			}
		}
		time.Sleep(29 * day)
		answerOn(t, t.Context(), l, kept)
		there("after 29 days", b, true)
		time.Sleep(2 * day)
		answerOn(t, t.Context(), l, kept)
		there("after 31 days, used since", a, true)
		there("after 31 days, unused", b, false)
		time.Sleep(31 * day)
		answer(t, l)
		there("31 days on, unused", a, false)
		if all := entries(t, filepath.Dir(a), ""); len(all) != 0 {
			t.Errorf("%q are left", all)
		}
		if got, err := use(t, answerOn(t, t.Context(), l, kept), "skill_read", read("s:a", "bin/lib.sh").args); err != nil || !strings.Contains(textOf(got), "echo lib") {
			t.Errorf("a read of the lost copy gave %+v, error %v", got, err)
		}
		there("read again", a, true)
	})
}

func TestWithNoSafeCacheASkillLoadsFromItsSource(t *testing.T) {
	asUser(t)
	for name, c := range map[string]struct {
		prepare func(t *testing.T, dir string) (cache string)
		want    string
	}{
		"unwritable": {func(t *testing.T, dir string) string {
			changeMode(t, dir, 0o500)
			return dir
		}, "permission denied"},
		"not made, in an unwritable one": {func(t *testing.T, dir string) string {
			changeMode(t, dir, 0o500)
			return filepath.Join(dir, "cache")
		}, "permission denied"},
		"open to others": {func(t *testing.T, dir string) string {
			changeMode(t, dir, 0o777)
			return dir
		}, "has mode 0777, so other users can write to it"},
		"another user's": {func(*testing.T, string) string { return "/" }, "/ doesn't belong to the current user"},
		"open to others below": {func(t *testing.T, dir string) string {
			write(t, dir, map[string]string{"_/s/x": ""})
			changeMode(t, filepath.Join(dir, "_", "s"), 0o777)
			return dir
		}, "has mode 0777, so other users can write to it"},
		"a file": {func(t *testing.T, dir string) string {
			write(t, dir, map[string]string{"file": ""})
			return filepath.Join(dir, "file")
		}, "not a directory"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Cleanup(func() { changeMode(t, dir, 0o700) })
			var told faults
			l := library(t, skill.Options{Cache: c.prepare(t, dir), Report: told.add}, skill.Named{Name: "s", Source: skill.FS(tree(withScript()))})
			s := newSession(t)
			got := answering(t, l, s, nil, []step{load("s:a")}, []step{read("s:a", "bin/lib.sh")}, []step{load("s:a")})
			if !strings.Contains(got[0], "Do it.") || !strings.Contains(got[0], "its scripts can't be run") || directoryIn(got[0]) != "" {
				t.Errorf("the load gave %q, want the skill, with no directory", got[0])
			}
			if !strings.Contains(got[1], "echo lib") || !strings.Contains(got[2], unchanged) {
				t.Errorf("a read and a second load gave %q", got[1:])
			}
			told.check(t, c.want)
			if copies, _ := filepath.Glob(filepath.Join(dir, "_", "s", "a", "*")); len(copies) != 0 {
				t.Errorf("copies were made: %q", copies)
			}
		})
	}
}

func TestAVersionIsReadFromItsSourceOnce(t *testing.T) {
	cache, opened := t.TempDir(), 0
	from := skill.Named{Name: "s", Source: versioned("v1", tree(withScript()), &opened)}
	l := library(t, skill.Options{Cache: cache}, from)
	for range 2 {
		got := answering(t, l, newSession(t), nil, []step{load("s:a")}, []step{read("s:a", "bin/lib.sh"), load("s:a")})
		if !strings.Contains(got[0], "Do it.") || !strings.Contains(got[1], "echo lib") {
			t.Errorf("the calls gave %q", got)
		}
	}
	if opened != 1 {
		t.Errorf("the source was opened %d times, want once", opened)
	}
	opened = 0
	from.Source = versioned("v2", tree(withScript()), &opened)
	if got := answering(t, library(t, skill.Options{Cache: cache}, from), newSession(t), nil, []step{load("s:a")}); opened != 1 || directoryIn(got[0]) == "" {
		t.Errorf("another version gave %q after %d opens, want one", got, opened)
	}
}

func TestALoadedVersionIsReadAfterItsSourceChanges(t *testing.T) {
	for name, versions := range map[string][2]string{"with versions": {"v1", "v2"}, "without": {}} {
		t.Run(name, func(t *testing.T) {
			streams, cache := t.TempDir(), t.TempDir()
			s, err := session.Sessions{Streams: jsonltest.Open(t, streams).Streams(), ScratchDir: t.TempDir()}.Create(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			files := tree(withScript())
			from := skill.FS(files)
			if versions[0] != "" {
				from = versioned(versions[0], files, new(int))
			}
			dir := directoryIn(answering(t, library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: from}), s, nil, []step{load("s:a")})[0])
			if got := jsonltest.Output(t, "read", streams, cache, s.ID(), versions[1]); !strings.Contains(got, "echo lib") {
				t.Errorf("another process read %q, want the file as it was loaded", got)
			}

			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			l := library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: from})
			if got := answering(t, l, s, nil, []step{read("s:a", "bin/lib.sh")}); !strings.Contains(got[0], "echo lib") {
				t.Errorf("with the copy lost a read gave %q", got)
			}
			checkCopy(t, dir, withScript())

			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			files["a/bin/lib.sh"] = &fstest.MapFile{Data: []byte("echo changed\n")}
			if versions[1] != "" {
				from = versioned(versions[1], files, new(int))
			}
			l = library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: from})
			got := answering(t, l, s, nil, []step{read("s:a", "bin/lib.sh")}, []step{load("s:a")}, []step{read("s:a", "bin/lib.sh")})
			if !strings.Contains(got[0], "changed since it was loaded") || !strings.Contains(got[0], "load it again with skill_load") {
				t.Errorf("with the copy lost and the source changed a read gave %q", got[0])
			}
			if !strings.Contains(got[1], "Do it.") || !strings.Contains(got[2], "echo changed") {
				t.Errorf("loading it again and reading gave %q", got[1:])
			}
		})
	}
}

func TestAHostileFileNameLeavesNoWrongCopy(t *testing.T) {
	parent := t.TempDir()
	for name, c := range map[string]struct{ file, load, why string }{
		"a zero byte":      {"a/bad\x00name", "its scripts can't be run", "no file can have this name here"},
		"a way out":        {"a/bin/../../../../../../escaped", `named \"..\", which no path can hold`, ""},
		"itself":           {"a/bin/./escaped", `named \".\", which no path can hold`, ""},
		"a file as a path": {"a/bin/lib.sh/escaped", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var told faults
			cache := filepath.Join(parent, "cache")
			files := tree(withScript())
			files[c.file] = &fstest.MapFile{Data: []byte("#!/bin/sh\n")}
			l := library(t, skill.Options{Cache: cache, Report: told.add}, skill.Named{Name: "s", Source: skill.FS(files)})
			got := answering(t, l, newSession(t), nil, []step{load("s:a")})[0]
			if !strings.Contains(got, c.load) {
				t.Errorf("the load gave %q, want %q", got, c.load)
			}
			if c.why != "" {
				told.check(t, c.why)
			}
			err := filepath.WalkDir(parent, func(at string, _ fs.DirEntry, err error) error {
				if path.Base(filepath.ToSlash(at)) == "escaped" {
					t.Errorf("%s was written", at)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNamesThatDifferInCaseAreCopiedApartOrNotAtAll(t *testing.T) {
	for name, more := range map[string]map[string]string{
		"files":       {"a/notes": "one", "a/NOTES": "two"},
		"directories": {"a/docs/x": "one", "a/DOCS/y": "two"},
	} {
		t.Run(name, func(t *testing.T) {
			var told faults
			files := withScript()
			maps.Copy(files, more)
			l := library(t, skill.Options{Report: told.add}, skill.Named{Name: "s", Source: skill.FS(tree(files))})
			got := answering(t, l, newSession(t), nil, []step{load("s:a")})[0]
			if dir := directoryIn(got); dir != "" {
				checkCopy(t, dir, files)
				return
			}
			told.check(t, "")
			if !strings.Contains(got, "Do it.") || !strings.Contains(got, "its scripts can't be run") {
				t.Errorf("the load gave %q", got)
			}
		})
	}
}

func TestACopiedSkillOutlivesItsSource(t *testing.T) {
	down := false
	asked := 0
	list := listing(listed("a", "d")).list
	from := source{files: tree(withScript()), list: func(ctx context.Context) ([]skill.Listed, error) {
		asked++
		if down {
			return nil, errors.New("no route")
		}
		return list(ctx)
	}}
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: from})
	s := newSession(t)
	dir := directoryIn(answering(t, l, s, nil, []step{load("s:a")})[0])
	down, asked = true, 0
	got := answering(t, l, s, nil, []step{read("s:a", "bin/lib.sh")})
	if !strings.Contains(got[0], "echo lib") || asked != 1 {
		t.Errorf("a read with the source down gave %q after %d listings, want the file after the answer's own", got, asked)
	}
	checkCopy(t, dir, withScript())
	if got := answering(t, l, newSession(t), nil, []step{load("s:a")}); !strings.Contains(got[0], "unavailable now: s") {
		t.Errorf("a new load gave %q", got)
	}
}

func TestASlowSourceIsWaitedForNoLongerThanAsked(t *testing.T) {
	for name, c := range map[string]struct {
		version string
		want    string
	}{
		"in the copy":        {"v1", ""},
		"reading it through": {"", "it took longer than 2s to read the skill from its source"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var told faults
				slow := watched{tree(withScript()), func(name string) {
					if name == "a/bin/run.sh" {
						time.Sleep(time.Hour)
					}
				}}
				cache := t.TempDir()
				l := library(t, skill.Options{Cache: cache, FetchWait: 2 * time.Second, Report: told.add},
					skill.Named{Name: "s", Source: versioned(c.version, slow, new(int))})
				a, start := answer(t, l), time.Now()
				result, err := use(t, a, "skill_load", load("s:a").args)
				if took := time.Since(start); took != 2*time.Second {
					t.Errorf("the load took %v, want 2s", took)
				}
				time.Sleep(2 * time.Hour)
				if c.want != "" {
					if err == nil || !strings.Contains(err.Error(), c.want) {
						t.Errorf("the load's error is %v, want %q", err, c.want)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if got := textOf(result); !strings.Contains(got, "Do it.") || !strings.Contains(got, "its scripts can't be run") {
					t.Errorf("the load gave %q", got)
				}
				told.check(t, "it took longer than 2s to copy the skill")
				if left := entries(t, filepath.Join(cache, "_", "s", "a"), ""); len(left) != 0 {
					t.Errorf("the copy given up left %q", left)
				}
			})
		})
	}
}

func TestASkillThatChangesAsItIsCopiedHasNoCopy(t *testing.T) {
	files, opened := tree(withScript()), 0
	changing := watched{files, func(name string) {
		if name != "a/bin/lib.sh" {
			return
		}
		if opened++; opened == 2 {
			files[name] = &fstest.MapFile{Data: []byte("echo changed\n")}
		}
	}}
	var told faults
	cache := t.TempDir()
	l := library(t, skill.Options{Cache: cache, Report: told.add}, skill.Named{Name: "s", Source: skill.FS(changing)})
	s := newSession(t)
	if got := answering(t, l, s, nil, []step{load("s:a")}); !strings.Contains(got[0], "its scripts can't be run") {
		t.Errorf("the load gave %q", got)
	}
	told.check(t, "changed while it was copied")
	if left := entries(t, filepath.Join(cache, "_", "s", "a"), ""); len(left) != 0 {
		t.Errorf("the copy given up left %q", left)
	}
	if got := answering(t, l, s, nil, []step{load("s:a")}); directoryIn(got[0]) == "" || !strings.Contains(got[0], "Do it.") {
		t.Errorf("the next load gave %q, want the changed skill, copied", got)
	}
}

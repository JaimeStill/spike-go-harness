package skill_test

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/skill"
)

const (
	scriptsAbove = "\nIts scripts, each by its whole path, as a command takes it. To use one, run it by that path rather than read it and retype it:\n"
	othersAbove  = "\nIts other files, which skill_read reads by path:\n"
	byHand       = " (not executable: put its interpreter ahead of the path)"
)

func listedUnder(text, above string) []string {
	_, rest, _ := strings.Cut(text, above)
	var entries []string
	for line := range strings.Lines(rest) {
		entry, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "- ")
		if !ok {
			break
		}
		entries = append(entries, entry)
	}
	return entries
}

func checkListed(t *testing.T, what, text string, scripts, others []string) {
	t.Helper()
	if got := listedUnder(text, scriptsAbove); !slices.Equal(got, scripts) {
		t.Errorf("%s lists the scripts %q, want %q", what, got, scripts)
	}
	if got := listedUnder(text, othersAbove); !slices.Equal(got, others) {
		t.Errorf("%s lists the other files %q, want %q", what, got, others)
	}
}

func TestScriptsAreListedByThePathThatRunsThem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no file has an execute bit here")
	}
	files := map[string]string{
		"a/SKILL.md": header("a", "d"), "a/bin/run.sh": "#!/bin/sh\n", "a/bin/bare.py": "#!/usr/bin/env python3\n",
		"a/bin/tool": "echo tool\n", "a/bin/lib.sh": "echo lib\n", "a/.hidden/hook": "#!/bin/sh\n",
	}
	for kind, c := range map[string]struct {
		onDisk, versioned bool
		unusable          bool
		scripts, others   []string
	}{
		"on disk":           {onDisk: true, scripts: []string{"bin/bare.py" + byHand, "bin/run.sh", "bin/tool", ".hidden/hook" + byHand}, others: []string{"bin/lib.sh"}},
		"a copy":            {scripts: []string{"bin/bare.py", "bin/run.sh", ".hidden/hook"}, others: []string{"bin/lib.sh", "bin/tool"}},
		"a versioned copy":  {versioned: true, scripts: []string{"bin/bare.py", "bin/run.sh", ".hidden/hook"}, others: []string{"bin/lib.sh", "bin/tool"}},
		"no copy":           {unusable: true, others: []string{"bin/bare.py", "bin/lib.sh", "bin/run.sh", "bin/tool", ".hidden/hook"}},
		"versioned no copy": {versioned: true, unusable: true, others: []string{"bin/bare.py", "bin/lib.sh", "bin/run.sh", "bin/tool", ".hidden/hook"}},
	} {
		t.Run(kind, func(t *testing.T) {
			top := real(t, t.TempDir())
			src := changingSkills("a")
			src.files = tree(files)
			var from skill.Source = src
			edit := func() {
				src.edit("a", "Do it anew.")
				src.versions["a"] = map[bool]string{true: "v2"}[c.versioned]
			}
			if c.versioned {
				src.versions["a"] = "v1"
			}
			if c.onDisk {
				write(t, top, files)
				for _, name := range []string{"run.sh", "tool"} {
					changeMode(t, filepath.Join(top, "a", "bin", name), 0o755)
				}
				from = skill.Dir(top)
				edit = func() { write(t, top, map[string]string{"a/SKILL.md": header("a", "d") + "Do it anew.\n"}) }
			}
			cache := filepath.Join(top, "cache")
			if c.unusable {
				write(t, top, map[string]string{"cache": "a file"})
			}
			l := library(t, skill.Options{Cache: cache}, skill.Named{Name: "s", Source: from})
			check := func(what, text string, others []string) {
				t.Helper()
				var want []string
				for _, name := range c.scripts {
					want = append(want, directoryIn(text)+"/"+name)
				}
				checkListed(t, what, text, want, others)
				if got := strings.Contains(text, "its scripts can't be run"); got != c.unusable {
					t.Errorf("%s says that the scripts can't be run: %t", what, got)
				}
			}
			h := &host{library: l, session: newSession(t)}
			texts, _ := h.ask(t, []step{load("s:a")}, []step{load("s:a")})
			check("the load", texts[0], c.others)
			if !strings.Contains(texts[1], unchanged) {
				t.Fatalf("the second load gave %q, want a note", texts[1])
			}
			check("the note", texts[1], nil)

			edit()
			h.ask(t)
			checkReloads(t, "after the edit", h.session, "Do it anew.")
			reloaded := reloads(h.session)[0].text
			check("the reload", reloaded, c.others)

			chosen := chosenText(t, choosing(t, (&host{library: l, session: newSession(t)}).answer(t), "a", userSays("go")))
			_, reloaded, _ = strings.Cut(reloaded, "\n")
			_, chosen, _ = strings.Cut(chosen, "\n")
			if chosen != reloaded {
				t.Errorf("a choice gave %q, and a reload %q", chosen, reloaded)
			}
		})
	}
}

func TestAScriptsPathRunsAsPrinted(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("there is no bash to run a script with")
	}
	for name, at := range map[string]string{
		"plain":               "plain-1.0_x",
		"shell characters":    "it's  $HOME `id` \"a\" \\b; & (c) é*",
		"control characters":  "a\ttab's\nline \\ é",
		"not valid as UTF-8":  "bad\xff\xfe'name",
		"an invisible letter": "left\u202eright",
	} {
		for _, kind := range []string{"on disk", "a copy"} {
			t.Run(name+" "+kind, func(t *testing.T) {
				top := filepath.Join(real(t, t.TempDir()), at)
				within := strings.ToValidUTF8(at, "")
				inside := "a/" + within + "/run.sh"
				files := map[string]string{"a/SKILL.md": header("a", "d"), inside: "#!/bin/sh\necho \"ran with $1\"\n"}
				from := skill.FS(tree(files))
				if kind == "on disk" {
					write(t, top, files)
					changeMode(t, filepath.Join(top, inside), 0o700)
					from = skill.Dir(top)
				}
				l := library(t, skill.Options{Cache: filepath.Join(top, "cache")}, skill.Named{Name: "s", Source: from})
				text := answering(t, l, newSession(t), nil, []step{load("s:a")})[0]
				printed := listedUnder(text, scriptsAbove)
				if len(printed) != 1 {
					t.Fatalf("the load gave %q, want one script on one line", text)
				}
				if name == "plain" && printed[0] != filepath.Join(directoryIn(text), within, "run.sh") {
					t.Errorf("a plain path is printed as %s", printed[0])
				}
				if out, err := exec.Command(bash, "-c", printed[0]+" Ada").CombinedOutput(); err != nil || string(out) != "ran with Ada\n" {
					t.Errorf("%s gave %q, error %v", printed[0], out, err)
				}
			})
		}
	}
}

func TestTheListsOfScriptsAreCapped(t *testing.T) {
	files := map[string]string{"a/SKILL.md": header("a", "d")}
	for i := range 300 {
		files[fmt.Sprintf("a/bin/s%03d", i)] = "#!/bin/sh\n"
	}
	texts := answering(t, library(t, skill.Options{}, skill.Named{Name: "s", Source: skill.FS(tree(files))}),
		newSession(t), nil, []step{load("s:a")}, []step{load("s:a")})
	for i, most := range []int{4_000, 1_000} {
		entries := listedUnder(texts[i], scriptsAbove)
		if len(entries) == 0 {
			t.Fatalf("load %d lists no scripts", i)
		}
		shown := len(entries) - 1
		size := 0
		for _, entry := range entries[:shown] {
			size += len("- " + entry + "\n")
		}
		if shown < 2 || size > most || size < most-300 {
			t.Errorf("load %d shows %d scripts in %d characters, want as many as fit in %d", i, shown, size, most)
		}
		if want := fmt.Sprintf("and %d more", 300-shown); entries[shown] != want {
			t.Errorf("load %d ends its scripts with %q, want %q", i, entries[shown], want)
		}
	}
}

package skill_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/JaimeStill/spike-go-harness/skill"
)

func header(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\nDo it.\n"
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

func real(t *testing.T, path string) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestASourceListsEachDirectoryWithASkillFile(t *testing.T) {
	files := map[string]string{
		"review/SKILL.md": "---\nname: review\ndescription: Reviews code.\nlicense: MIT\ncompatibility: Needs git\n" +
			"allowed-tools: Bash(git:*) Read\nmetadata:\n  author: &who lab\n  by: *who\n  version: 1.0\n  nested: {a: b}\nlater: 1\n---\n",
		"review/inner/SKILL.md": header("inner", "Too deep."),
		"tools/SKILL.md":        "---\nname: tools\ndescription: d\nallowed-tools: [Read, Grep]\n---\n",
		"notes/README.md":       "no skill",
		"SKILL.md":              header("top", "Not in a directory."),
	}
	onDisk := t.TempDir()
	write(t, onDisk, files)
	want := []skill.Listed{
		{Name: "review", Meta: skill.Meta{
			Name: "review", Description: "Reviews code.", License: "MIT", Compatibility: "Needs git",
			AllowedTools: "Bash(git:*) Read", Metadata: map[string]string{"author": "lab", "by": "lab", "version": "1.0"},
		}},
		{Name: "tools", Meta: skill.Meta{Name: "tools", Description: "d", AllowedTools: "Read Grep"}},
	}
	for name, from := range map[string]skill.Source{"FS": skill.FS(tree(files)), "Dir": skill.Dir(onDisk)} {
		t.Run(name, func(t *testing.T) {
			got, err := from.List(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for i := range got {
				dir := ""
				if name == "Dir" {
					dir = filepath.Join(real(t, onDisk), got[i].Name)
				}
				if got[i].Dir != dir {
					t.Errorf("%s has the Dir %q, want %q", got[i].Name, got[i].Dir, dir)
				}
				got[i].Dir = ""
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("List =\n%+v, want\n%+v", got, want)
			}
		})
	}
}

func TestDirFollowsALinkToASkillAndNoneOutOfIt(t *testing.T) {
	top, elsewhere := t.TempDir(), t.TempDir()
	write(t, elsewhere, map[string]string{"kept/SKILL.md": header("linked", "Kept elsewhere."), "secret.md": header("stolen", "Secret.")})
	write(t, top, map[string]string{"stolen/notes.md": "", "README.md": ""})
	link(t, filepath.Join(elsewhere, "kept"), filepath.Join(top, "linked"))
	link(t, filepath.Join(elsewhere, "secret.md"), filepath.Join(top, "stolen", "SKILL.md"))
	link(t, filepath.Join(elsewhere, "gone"), filepath.Join(top, "dangling"))
	got, err := skill.Dir(top).List(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("List = %+v, error %v; want linked and stolen", got, err)
	}
	if got[0].Name != "linked" || got[0].Err != nil || got[0].Dir != filepath.Join(real(t, elsewhere), "kept") {
		t.Errorf("the linked skill is %+v, want its real directory", got[0])
	}
	if got[1].Name != "stolen" || got[1].Err == nil || got[1].Meta.Description != "" {
		t.Errorf("the skill whose file leaves it is %+v, want an error and nothing read", got[1])
	}
}

func TestDirWhosePathIsMissingFails(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		if got, err := skill.Dir(path).List(t.Context()); err == nil || got != nil {
			t.Errorf("List of %q = %+v, error %v; want an error alone", path, got, err)
		}
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := skill.Dir(missing).List(t.Context()); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), missing) {
		t.Errorf("error = %v, want one that names %s and matches fs.ErrNotExist", err, missing)
	}
}

func TestOpenGivesASkillsFilesUntilItsContextIsDone(t *testing.T) {
	files := map[string]string{"review/SKILL.md": header("review", "d"), "review/scripts/run.sh": "#!/bin/sh\n", "plain": ""}
	onDisk := t.TempDir()
	write(t, onDisk, files)
	for name, from := range map[string]skill.Source{"FS": skill.FS(tree(files)), "Dir": skill.Dir(onDisk)} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			opened, err := from.Open(ctx, "review")
			if err != nil {
				t.Fatal(err)
			}
			if err := fstest.TestFS(opened, "SKILL.md", "scripts/run.sh"); err != nil {
				t.Error(err)
			}
			f, err := opened.Open("SKILL.md")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			cancel()
			if _, err := io.ReadAll(f); !errors.Is(err, context.Canceled) {
				t.Errorf("a read once ctx is done: error %v, want context.Canceled", err)
			}
			if _, err := fs.ReadFile(opened, "SKILL.md"); !errors.Is(err, context.Canceled) {
				t.Errorf("an open once ctx is done: error %v, want context.Canceled", err)
			}
			for _, bad := range []string{"missing", "plain", "..", "review/scripts", ""} {
				if _, err := from.Open(t.Context(), bad); err == nil {
					t.Errorf("Open(%q) has no error", bad)
				}
			}
		})
	}
}

func TestAnAnswerReportsEachFaultySkill(t *testing.T) {
	long := strings.Repeat("é", 1025)
	unsafeName := "the directory name %q is unsafe: want 1 to 64 letters a to z, digits, hyphens, underscores, " +
		"and periods, with a letter or a digit first and no period last"
	cases := map[string]struct {
		dir, file, want string
		line            string
	}{
		"sound":                 {"review", header("review", "Reviews."), "", "- s:review: Reviews.\n"},
		"description that fits": {"review", header("review", long[2:]), "", "- s:review: " + long[2:] + "\n"},
		"no description":        {"review", "---\nname: review\n---\n", "the skill has no description", ""},
		"blank description":     {"review", "---\nname: review\ndescription: \" \\n\"\n---\n", "the skill has no description", ""},
		"no frontmatter":        {"review", "Do it.", "SKILL.md: frontmatter: the file doesn't start with a line of ---", ""},
		"frontmatter unclosed":  {"review", "---\nname: review\n", "SKILL.md: frontmatter: no line of --- closes the header", ""},
		"unsafe name":           {"re view", header("review", "d"), strings.Replace(unsafeName, "%q", `"re view"`, 1), ""},
		"unsafe first":          {".review", header(".review", "d"), strings.Replace(unsafeName, "%q", `".review"`, 1), ""},
		"unlike its directory":  {"review", header("audit", "Reviews."), `the skill names itself "audit", unlike its directory, "review", which it is known by`, "- s:review: Reviews.\n"},
		"long description":      {"review", header("review", long), "the description has 1025 characters, more than 1024", "- s:review: " + long[:1023*2] + "…\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			l := library(t, skill.Options{}, skill.Named{Name: "s", Source: skill.FS(tree(map[string]string{c.dir + "/SKILL.md": c.file}))})
			got := answer(t, l)
			var want []fault
			if c.want != "" {
				want = []fault{{"s", c.dir, c.want}}
			}
			checkReports(t, got.Reports, want...)
			if c.line == "" && got.Instructions != "" || !strings.Contains(got.Instructions, c.line) {
				t.Errorf("the instructions are %q, want %q in them", got.Instructions, c.line)
			}
		})
	}
}

func TestTheFileOfASkillMustBeARegularOne(t *testing.T) {
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: skill.FS(tree(map[string]string{"review/SKILL.md/x": ""}))})
	checkReports(t, answer(t, l).Reports, fault{"s", "review", "SKILL.md isn't a regular file"})
}

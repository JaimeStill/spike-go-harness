package skills_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store/memory"

	"github.com/JaimeStill/spike-go-harness/lab/skills"
)

const notSeen = "This reads the page as text. It can't see what a script loads as it runs, what a listed file loads in turn, or what an iframe's srcdoc loads.\n"

func TestTheShippedSkillsHaveNoFault(t *testing.T) {
	l, err := skill.New("harness-lab", []skill.Named{{Name: "harness-lab", Source: skill.FS(skills.Files())}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache")})
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, err := l.Answer(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Reports) > 0 || !strings.Contains(a.Instructions, "\n- harness-lab:artifact-page: ") {
		t.Errorf("the skills have the faults %v and the instructions %q, want none and artifact-page", a.Reports, a.Instructions)
	}
}

func TestTheSkillNamesEachOfItsFilesAndLinksToNoOther(t *testing.T) {
	main, err := fs.ReadFile(skills.Files(), "artifact-page/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	err = fs.WalkDir(skills.Files(), "artifact-page", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || path.Base(name) == "SKILL.md" {
			return err
		}
		if within := strings.TrimPrefix(name, "artifact-page/"); !strings.Contains(string(main), within) {
			t.Errorf("the skill file doesn't name %s", within)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range regexp.MustCompile(`\]\(([^)]+)\)`).FindAllStringSubmatch(string(main), -1) {
		if _, err := fs.Stat(skills.Files(), path.Join("artifact-page", link[1])); err != nil {
			t.Errorf("the skill file links to %s: %v", link[1], err)
		}
	}
}

func TestTheScriptListsTheOutsideFilesAPageLoads(t *testing.T) {
	for name, tc := range map[string]struct {
		page string
		want []string
	}{
		"nothing": {"", nil},
		"what is inside, or only linked to": {
			`<!doctype html><title>Tides <img src=t.png></title><link rel=canonical href="https://example.com/">
<a href="https://example.com/">More</a><img src="data:image/svg+xml,<svg><image href='a.png'/></svg>"><img src=" DATA:image/png;base64,AA==">
<style>/* url(a.png) */ .a { background: url("data:image/svg+xml,<svg/>") } .b::after { content: "url(b.png)" } #c { fill: url(#grad) }</style>
<!-- <script src="old.js"></script> --><script type="text/template"><img src="c.png"></script>
<script>if (a <b) { x = "important" + "./no.js"; }</script><svg><use href="#sym"/></svg>`, nil,
		},
		"scripts": {
			"<script src=\"https://cdnjs.cloudflare.com/ajax/libs/d3/7.9.0/d3.min.js\"></script>\n<SCRIPT\n  SRC='//unpkg.com/x.js'></SCRIPT>",
			[]string{"line 1: script https://cdnjs.cloudflare.com/ajax/libs/d3/7.9.0/d3.min.js", "line 2: script //unpkg.com/x.js"},
		},
		"modules": {
			`<script type="importmap">{"imports": {"three": "https://esm.sh/three", "own": "data:text/javascript,1"}}</script>
<script type="module">import * as T from "three"; import {a} from './a.js'
import "../b.js"; if (1 < 2) await import("./c.js"); export * from "/d.js"</script>`,
			[]string{"line 1: script https://esm.sh/three", "line 2: script ./a.js", "line 2: script ../b.js", "line 2: script ./c.js", "line 2: script /d.js"},
		},
		"styles": {
			`<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=A&amp;display=swap"><link rel=preload href=p.woff2>
<style>@import "a.css"; @import url(b.css) screen;
@font-face { src: url("f.woff2") format("woff2"), url(data:font/woff2;base64,AA==) } .a { background: url( bg.png ) }</style>
<p style="background: url('inline.png')">`,
			[]string{
				"line 1: stylesheet https://fonts.googleapis.com/css2?family=A&display=swap", "line 1: preload p.woff2",
				"line 2: stylesheet a.css", "line 2: stylesheet b.css", "line 2: font f.woff2", "line 2: image bg.png", "line 4: image inline.png",
			},
		},
		"images, media, and frames": {
			`<img alt="a > b" src=a.png srcset="a.png 1x, b.png 2x"><video src="v.mp4" poster=p.jpg></video><audio><source src=s.mp3></audio>
<iframe src="https://maps.example/"></iframe><iframe srcdoc="<img src=n.png>" src=o.html></iframe><object data=o.pdf></object>`,
			[]string{
				"line 1: image a.png", "line 1: image b.png", "line 1: media v.mp4", "line 1: image p.jpg", "line 1: media s.mp3",
				"line 2: frame https://maps.example/", "line 2: frame o.pdf",
			},
		},
		"an SVG": {
			`<?xml-stylesheet href="s.css"?><svg xmlns="http://www.w3.org/2000/svg"><image xlink:href="p.png"/><script href="s.js"/></svg>`,
			[]string{"line 1: stylesheet s.css", "line 1: image p.png", "line 1: script s.js"},
		},
		"an address with a line break and an escape": {"<img src=\"a\n.png\x1b[2J\">", []string{"line 1: image a.png [2J"}},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := outsideFiles(t, "page.html", tc.page)
			if err != nil {
				t.Fatalf("the script failed: %v", err)
			}
			if got := listedFiles(out); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("the script lists\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			if none := strings.Contains(out, "No outside files found.\n"); none != (len(tc.want) == 0) || !strings.HasSuffix(out, notSeen) {
				t.Errorf("the script says %q, want whether there are none, and what it can't see", out)
			}
		})
	}
}

func TestTheScriptSaysWhereItStopsReading(t *testing.T) {
	for page, want := range map[string]string{
		`<a title="x><img src=a.png>`: "line 1: the tag a never ends, so nothing after it is read.",
		`<!-- <img src=a.png>`:        "A comment never ends, so nothing after its start is read.",
	} {
		if out, err := outsideFiles(t, "page.html", page); err != nil || !strings.Contains(out, want) {
			t.Errorf("for %q the script says %q, %v; want %q", page, out, err, want)
		}
	}
}

func TestTheScriptReadsAFileOfAnyName(t *testing.T) {
	for _, name := range []string{"-v.html", "a=b.html", "two words.html"} {
		if out, err := outsideFiles(t, name, "<img src=a.png>"); err != nil || !strings.Contains(out, "image a.png") {
			t.Errorf("for %q the script says %q, %v; want its image", name, out, err)
		}
	}
}

func TestTheScriptFailsOnNoPage(t *testing.T) {
	script, dir := writtenScript(t)
	for _, args := range [][]string{nil, {filepath.Join(dir, "none.html")}, {dir}} {
		if out, err := exec.CommandContext(t.Context(), "sh", append([]string{script}, args...)...).Output(); err == nil || len(out) > 0 {
			t.Errorf("with %q the script wrote %q and ended well, want a failure alone", args, out)
		}
	}
}

func outsideFiles(t *testing.T, name, page string) (string, error) {
	t.Helper()
	script, dir := writtenScript(t)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "sh", script, name)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func writtenScript(t *testing.T) (script, dir string) {
	t.Helper()
	for _, program := range []string{"sh", "awk"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(err)
		}
	}
	text, err := fs.ReadFile(skills.Files(), "artifact-page/scripts/outside-files.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	script = filepath.Join(dir, "outside-files.sh")
	if err := os.WriteFile(script, text, 0o600); err != nil {
		t.Fatal(err)
	}
	return script, dir
}

func listedFiles(out string) []string {
	var files []string
	for line := range strings.Lines(out) {
		if strings.HasPrefix(line, "line ") {
			files = append(files, strings.TrimSuffix(line, "\n"))
		}
	}
	return files
}

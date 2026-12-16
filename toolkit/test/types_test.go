package toolkit_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const (
	deck  = "text/markdown; variant=slides"
	cdnjs = "https://cdnjs.cloudflare.com/ajax/libs/"
)

func (f *fixture) registers(t *testing.T, types ...artifact.Type) {
	t.Helper()
	registered, err := artifact.NewTypes(types)
	if err != nil {
		t.Fatal(err)
	}
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	f.tools = append(kit.Files(), kit.Artifacts(registered)...)
}

func webTypes(t *testing.T, libraries ...string) []artifact.Type {
	t.Helper()
	html, htmlErr := artifact.HTML(libraries)
	xhtml, xhtmlErr := artifact.XHTML(libraries)
	if err := errors.Join(htmlErr, xhtmlErr); err != nil {
		t.Fatal(err)
	}
	return []artifact.Type{html, xhtml, artifact.SVG()}
}

func noting(media, suffix string) artifact.Type {
	return artifact.Type{Media: media, Suffix: suffix, Check: func(data []byte) (string, error) {
		return fmt.Sprintf("%s read %q. ", media, data), nil
	}}
}

func TestASaveFindsTheTypeAndChecksByIt(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	f.registers(t, noting(deck, ".slides.md"), noting("text/x-notes", ".md"), noting("text/html", ""))
	for _, c := range []struct{ path, name, given, want, checked string }{
		{path: "talk.slides.md", want: deck, checked: deck},
		{path: "TALK.Slides.MD", want: deck, checked: deck},
		{path: "draft", name: "talk.slides.md", want: deck, checked: deck},
		{path: "talk.slides.md", name: "talk", want: deck, checked: deck},
		{path: "talk.slides.md", name: "talk.md", want: "text/x-notes", checked: "text/x-notes"},
		{path: "talk.slides.md", given: "text/markdown", want: deck, checked: deck},
		{path: "talk.slides.md", given: "text/markdown; charset=utf-8", want: "text/markdown; charset=utf-8; variant=slides", checked: deck},
		{path: "draft", given: "Text/Markdown; variant=slides; charset=utf-8", want: "text/markdown; charset=utf-8; variant=slides", checked: deck},
		{path: "talk.slides.md", given: "text/html; charset=utf-8", want: "text/html; charset=utf-8", checked: "text/html"},
		{path: "talk.slides.md", given: "text/plain", want: "text/plain"},
		{path: "page.HTM", want: "text/html", checked: "text/html"},
		{path: "draft", given: "text/markdown", want: "text/markdown"},
		{path: "draft", want: "text/plain"},
		{path: "data.json", want: "application/json"},
	} {
		put(t, f.path(c.path), "x")
		a := args{"path": c.path, "name": c.name, "media_type": c.given}
		res, err := f.call(t.Context(), t, "save_artifact", a)
		if err != nil || len(res.Artifacts) != 1 {
			t.Fatalf("%v saved %d artifacts, %v", a, len(res.Artifacts), err)
		}
		note, want := "", ""
		if len(res.Parts) > 0 {
			note = res.Parts[0].(protocol.InputText).Text
		}
		if c.checked != "" {
			want = fmt.Sprintf("%s read %q. ", c.checked, "x")
		}
		if got := res.Artifacts[0].Type; got != c.want || note != want {
			t.Errorf("%v saved as %q, noting %q, want %q, noting %q", a, got, note, c.want, want)
		}
	}
}

func TestARefusalSavesNothingAndSaysWhatToFix(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	checks := 0
	f.registers(t, artifact.Type{Media: deck, Suffix: ".slides.md", Check: func(data []byte) (string, error) {
		checks++
		if !strings.HasPrefix(string(data), "# ") {
			return "a note that is dropped", fmt.Errorf("slide 1 has no title: %w", tool.ErrSuspend)
		}
		return "", nil
	}})
	put(t, f.path("talk.slides.md"), "plain")
	save := step{"save_artifact", args{"path": "talk.slides.md"}}
	outputs, result := f.answer(t, nil, save,
		step{"fs_write", args{"path": "talk.slides.md", "content": "# One"}}, save)
	if want := cant("can't save talk.slides.md: it was refused as %s, so nothing was saved: slide 1 has no title: %v", deck, tool.ErrSuspend); len(outputs) != 3 || outputs[0] != want {
		t.Fatalf("the saves gave %q, want the first to be %q", outputs, want)
	}
	if want := "[artifact talk.slides.md saved as version 1, " + deck + ", 5 bytes]"; outputs[2] != want || len(result.Pending) != 0 || checks != 2 {
		t.Errorf("the second save gave %q after %d checks with %d pending, want %q", outputs[2], checks, len(result.Pending), want)
	}
}

func TestTheNoteComesBeforeTheVersionAndARerunRepeatsIt(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	f.registers(t, webTypes(t)...)
	content := `<script type=importmap>{"imports":{"c":"./c.js","a":"./a.js","b":"./b.js"}}</script><img src=a.png>`
	put(t, f.path("page.html"), content)
	put(t, f.path("whole.html"), `<p>a`)
	const note = `Expect these outside references not to load when the file is opened: "./a.js", "./b.js", "./c.js", "a.png". ` +
		"Put what the file needs inside it, images and fonts as data: URLs, and save it again."
	save := step{"save_artifact", args{"path": "page.html"}}
	f.gives(t, []step{save, save, {"save_artifact", args{"path": "whole.html"}}},
		fmt.Sprintf("%s[artifact page.html saved as version 1, text/html, %d bytes]", note, len(content)),
		fmt.Sprintf("%s[artifact page.html saved as version 2, text/html, %d bytes]", note, len(content)),
		"[artifact whole.html saved as version 1, text/html, 4 bytes]")
}

func TestANoteThatIsntTextIsMadeSafe(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	f.registers(t, artifact.Type{Media: "text/x", Suffix: ".x", Check: func([]byte) (string, error) { return "caf\xe9 ", nil }})
	put(t, f.path("a.x"), "")
	f.gives(t, []step{{"save_artifact", args{"path": "a.x"}}}, "caf� [artifact a.x saved as version 1, text/x, 0 bytes]")
}

func TestAPanickingCheckSavesNothingAndEndsTheAnswer(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	f.registers(t, artifact.Type{Media: "text/x", Suffix: ".x", Check: func([]byte) (string, error) { panic("the check broke") }})
	put(t, f.path("a.x"), "x")
	func() {
		defer func() {
			if got := recover(); got == nil || !strings.Contains(fmt.Sprint(got), "the check broke") {
				t.Errorf("the answer ended with the panic %v, want the check's", got)
			}
		}()
		f.answer(t, nil, step{"save_artifact", args{"path": "a.x"}})
	}()
	if held := session.Artifacts(f.session.Branch()); len(held) != 0 {
		t.Errorf("the session holds %+v, want nothing", held)
	}
}

func TestOnlyASaveBySaveArtifactIsChecked(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("a.x"), "early")
	f.answer(t, nil, step{"save_artifact", args{"path": "a.x"}})
	f.registers(t, artifact.Type{Media: "text/x", Suffix: ".x", Check: func([]byte) (string, error) { return "", errors.New("never right") }})
	f.tools = append(f.tools, tool.Tool{Name: "other", Facts: tool.Facts{Confined: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Artifacts: []tool.Artifact{{Name: "b.x", Type: "text/x", Data: []byte("other")}}}, nil
	}})
	f.gives(t, []step{{"other", args{}}, {"restore_artifact", args{"name": "a.x"}}},
		"[artifact b.x saved as version 1, text/x, 5 bytes]", "restored version 1 of 1 to a.x, 5 bytes, replacing the file that was there")
	var types []string
	for _, v := range session.Artifacts(f.session.Branch()) {
		types = append(types, v.Name+" "+v.Type)
	}
	if want := []string{"a.x text/plain", "b.x text/x"}; !slices.Equal(types, want) {
		t.Errorf("the session holds %q, want %q", types, want)
	}
}

func (f *fixture) told(t *testing.T) (description, mediaType string) {
	t.Helper()
	at := slices.IndexFunc(f.tools, func(declared tool.Tool) bool { return declared.Name == "save_artifact" })
	var schema struct {
		Properties map[string]struct{ Description string }
	}
	if err := json.Unmarshal(f.tools[at].Parameters, &schema, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	return f.tools[at].Description, schema.Properties["media_type"].Description
}

func TestTheModelReadsEachTypesLine(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	description, none := f.told(t)
	if strings.Contains(description, "media_type") || strings.Contains(none, "\n") || strings.Contains(description+none, "HTML") {
		t.Errorf("with no types the model reads %q and %q", description, none)
	}
	types := append(webTypes(t, cdnjs),
		artifact.Type{Media: deck, Suffix: ".slides.md", Create: `Put "---" between slides, \ included.`},
		artifact.Type{Media: "text/x-silent", Suffix: ".silent"},
		artifact.Type{Media: "text/x-bare", Create: "Bare."})
	f.registers(t, types...)
	description, listed := f.told(t)
	if len(description) >= 1024 || !strings.Contains(description, "media_type") {
		t.Errorf("the description has %d bytes, want fewer than 1024 that name media_type: %q", len(description), description)
	}
	lines := strings.Split(listed, "\n")
	want := []string{
		"- text/html (.html): " + types[0].Create, "- application/xhtml+xml (.xhtml): " + types[1].Create, "- image/svg+xml (.svg): " + types[2].Create,
		"- " + deck + ` (.slides.md): Put "---" between slides, \ included.`, "- text/x-bare: Bare.",
	}
	if !strings.HasPrefix(lines[0], none) || !slices.Equal(lines[1:], want) {
		t.Errorf("the media_type argument reads %q, want %q and then %q", listed, none, want)
	}
	t.Logf("the description has %d bytes, and media_type's %d", len(description), len(listed))
}

func TestWithNoTypeAPageIsSavedUnchecked(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("page.html"), "<img src=a.png>")
	f.gives(t, []step{{"save_artifact", args{"path": "page.html"}}}, "[artifact page.html saved as version 1, text/html, 15 bytes]")
}

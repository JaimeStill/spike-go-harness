package artifact_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/artifact"
)

const deck = "text/markdown; variant=slides"

func list(t *testing.T, types ...artifact.Type) artifact.Types {
	t.Helper()
	l, err := artifact.NewTypes(types)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestABadListIsRefusedNamingTheEntry(t *testing.T) {
	good := artifact.Type{Media: deck, Suffix: ".slides.md", Create: "A deck."}
	for name, c := range map[string]struct {
		bad  artifact.Type
		says string
	}{
		"no media type":              {artifact.Type{Suffix: ".a"}, `type 2, "": the Media isn't a media type`},
		"a word":                     {artifact.Type{Media: "markdown"}, `type 2, "markdown": the Media isn't`},
		"no subtype":                 {artifact.Type{Media: "text/"}, "the Media isn't"},
		"a wildcard":                 {artifact.Type{Media: "image/*"}, "the Media isn't"},
		"a broken parameter":         {artifact.Type{Media: "text/x; variant"}, "the Media isn't"},
		"invalid UTF-8":              {artifact.Type{Media: "text/x; a=\"\xff\""}, "the Media isn't"},
		"a suffix with no dot":       {artifact.Type{Media: "text/x", Suffix: "md"}, `type 2, "text/x": the Suffix "md" isn't`},
		"a dot alone":                {artifact.Type{Media: "text/x", Suffix: "."}, `the Suffix "." isn't`},
		"a suffix with a slash":      {artifact.Type{Media: "text/x", Suffix: ".a/b"}, "the Suffix"},
		"a suffix with a backslash":  {artifact.Type{Media: "text/x", Suffix: `.a\b`}, "the Suffix"},
		"a suffix with a line break": {artifact.Type{Media: "text/x", Suffix: ".a\n"}, "the Suffix"},
		"a suffix in invalid UTF-8":  {artifact.Type{Media: "text/x", Suffix: ".\xff"}, "the Suffix"},
		"two lines":                  {artifact.Type{Media: "text/x", Create: "One.\nTwo."}, `type 2, "text/x": the Create "One.\nTwo." isn't one line`},
		"a Unicode line separator":   {artifact.Type{Media: "text/x", Create: "One. Two."}, "isn't one line"},
		"a blank line":               {artifact.Type{Media: "text/x", Create: " "}, "isn't one line"},
		"a line in invalid UTF-8":    {artifact.Type{Media: "text/x", Create: "\xff"}, "isn't one line"},
		"a media type twice":         {artifact.Type{Media: "Text/Markdown;variant=\"SLIDES\""}, "type 1 has the same media type"},
		"a suffix twice":             {artifact.Type{Media: "text/x", Suffix: ".Slides.MD"}, `type 1 has the same Suffix, ".slides.md"`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := artifact.NewTypes([]artifact.Type{good, c.bad})
			if err == nil || len(got.All()) != 0 || !strings.HasPrefix(err.Error(), "artifact: type 2, ") || !strings.Contains(err.Error(), c.says) {
				t.Errorf("NewTypes = %d types, %v, want none and an error saying %q", len(got.All()), err, c.says)
			}
		})
	}
	list(t, good, artifact.Type{Media: "text/markdown"}, artifact.Type{Media: "text/markdown; variant=other"}, artifact.Type{Media: "text/x"})
}

func TestAListIsItsOwn(t *testing.T) {
	given := []artifact.Type{{Media: "Text/Markdown;variant=slides", Suffix: ".Slides.md", Create: "A deck."}, {Media: "text/x"}}
	l := list(t, given...)
	given[0] = artifact.Type{Media: "text/y"}
	l.All()[1].Media = "text/z"
	var media []string
	for _, each := range l.All() {
		media = append(media, each.Media)
	}
	if !slices.Equal(media, []string{deck, "text/x"}) || l.All()[0].Suffix != ".Slides.md" || l.All()[0].Create != "A deck." {
		t.Errorf("the list holds %+v, want what it was built from, the media types in standard form", l.All())
	}
	var none artifact.Types
	if _, ok := none.Match("text/html"); ok || len(none.All()) != 0 || none.MediaType("", "a.html") != "" || none.MediaType("Text/HTML", "a.html") != "Text/HTML" {
		t.Error("the zero value has a type")
	}
}

func TestATypeIsFoundByItsMediaTypeAlone(t *testing.T) {
	l := list(t,
		artifact.Type{Media: "text/markdown"},
		artifact.Type{Media: "text/markdown; a=1; variant=slides"},
		artifact.Type{Media: deck, Suffix: ".slides.md"},
		artifact.Type{Media: "text/markdown; variant=notes"},
		artifact.Type{Media: "text/markdown; b=1"},
		artifact.Type{Media: "application/x; a=1"},
	)
	for media, want := range map[string]string{
		"text/markdown":                  "text/markdown",
		"TEXT/Markdown":                  "text/markdown",
		"text/markdown; charset=utf-8":   "text/markdown",
		"text/markdown; variant=unknown": "text/markdown",
		deck:                             deck,
		"text/markdown; charset=utf-8; variant=slides": deck,
		"Text/Markdown; Variant=\"Slides\"":            deck,
		"text/markdown; variant=slides; a=1; c=2":      "text/markdown; a=1; variant=slides",
		"text/markdown; b=1; variant=notes":            "text/markdown; variant=notes",
		"application/x":                                "",
		"application/x; a=2":                           "",
		"text/plain":                                   "",
		"markdown":                                     "",
		"text/markdown; variant":                       "",
		"":                                             "",
	} {
		got, ok := l.Match(media)
		if got.Media != want || ok != (want != "") {
			t.Errorf("Match(%q) = %q, %v, want %q", media, got.Media, ok, want)
		}
	}
}

func TestTheMediaTypeAFileIsSavedWith(t *testing.T) {
	l := list(t,
		artifact.Type{Media: "text/x-md", Suffix: ".md"},
		artifact.Type{Media: deck, Suffix: ".Slides.md"},
		artifact.Type{Media: "text/html", Suffix: ".html"},
		artifact.Type{Media: "application/json; variant=canvas; v=1", Suffix: ".canvas"},
		artifact.Type{Media: "application/json; variant=canvas"},
		artifact.Type{Media: "application/json; v=2"},
	)
	for _, c := range []struct {
		name, given string
		names       []string
		want        string
	}{
		{"the longest suffix", "", []string{"talk.slides.md"}, deck},
		{"a shorter suffix", "", []string{"slides.md"}, "text/x-md"},
		{"any case", "", []string{"TALK.SLIDES.MD"}, deck},
		{"the first name's suffix", "", []string{"page.html", "talk.slides.md"}, "text/html"},
		{"the next name's suffix", "", []string{"talk", "dir/talk.slides.md"}, deck},
		{"no suffix", "", []string{"talk", "talk.txt"}, ""},
		{"no name", "", nil, ""},
		{"a given type of another kind", "text/plain", []string{"talk.slides.md"}, "text/plain"},
		{"a given type kept exactly", "Text/HTML;charset=utf-8", []string{"page.html"}, "Text/HTML;charset=utf-8"},
		{"a given type that isn't one", "markdown", []string{"talk.slides.md"}, "markdown"},
		{"parameters completed", "text/markdown", []string{"talk.slides.md"}, deck},
		{"parameters completed, others kept", "Text/Markdown; charset=UTF-8", []string{"talk.slides.md"}, "text/markdown; charset=UTF-8; variant=slides"},
		{"parameters completed from the next name", "text/markdown", []string{"page.html", "talk.slides.md"}, deck},
		{"parameters with no suffix", "text/markdown", []string{"talk.md"}, "text/markdown"},
		{"parameters given", "Text/Markdown; Variant=SLIDES; charset=utf-8", []string{"talk"}, "text/markdown; charset=utf-8; variant=slides"},
		{"another value given", "text/markdown; variant=gfm", []string{"talk.slides.md"}, "text/markdown; variant=gfm"},
		{"a type with fewer parameters given", "application/json; variant=canvas", []string{"a.canvas"}, "application/json; v=1; variant=canvas"},
		{"another type given", "application/json; v=2", []string{"a.canvas"}, "application/json; v=2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := l.MediaType(c.given, c.names...); got != c.want {
				t.Errorf("MediaType(%q, %q) = %q, want %q", c.given, c.names, got, c.want)
			}
		})
	}
}

func TestThePageTypesAreFoundByTheirSuffix(t *testing.T) {
	for name, want := range map[string]string{"a.html": page, "a.xhtml": xhtml, "a.svg": drawing, "a.htm": ""} {
		if got := web(t).MediaType("", name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
}

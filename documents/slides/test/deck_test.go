package slides_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/slides"
)

func TestAHostRegistersTheTypeAndADeckIsOfIt(t *testing.T) {
	types, err := artifact.NewTypes([]artifact.Type{{Media: "text/markdown", Suffix: ".md"}, slides.Type()})
	if err != nil {
		t.Fatal(err)
	}
	media := types.MediaType("text/markdown", "Talk.slides.md")
	deck, ok := types.Match(media)
	if media != "text/markdown; variant=slides" || !ok || deck.Suffix != ".slides.md" || deck.Check == nil || deck.Show == nil {
		t.Errorf("Talk.slides.md is %q, of %+v", media, deck)
	}
	for _, says := range []string{".slides.md", "line of just ---", "blank line above and below", "data: URLs"} {
		if !strings.Contains(deck.Create, says) {
			t.Errorf("Create = %q, want it to say %q", deck.Create, says)
		}
	}
}

func TestADeckSplitsWhereMarkdownHasALineOfDashes(t *testing.T) {
	for name, c := range map[string]struct {
		deck string
		want []string
	}{
		"one slide":                   {"a", []string{"<p>a</p>"}},
		"two slides":                  {"a\n\n---\n\nb", []string{"<p>a</p>", "<p>b</p>"}},
		"CRLF":                        {"a\r\n\r\n---\r\n\r\nb\r\n", []string{"<p>a</p>", "<p>b</p>"}},
		"a lone CR":                   {"a\r\r---\r\rb", []string{"<p>a</p>", "<p>b</p>"}},
		"indented, longer, spaced":    {"a\n\n   ------  \nb\n\n- - -\nc", []string{"<p>a</p>", "<p>b</p>", "<p>c</p>"}},
		"an empty slide between":      {"a\n\n---\n\n---\n\nb", []string{"<p>a</p>", "", "<p>b</p>"}},
		"an empty slide at each end":  {"---\n\na\n\n---\n", []string{"", "<p>a</p>", ""}},
		"a heading's underline":       {"a\n---\n\nb", []string{"<h2>a</h2>\n<p>b</p>"}},
		"a fenced block":              {"```\n---\n```", []string{"<pre tabindex=\"0\"><code>---\n</code></pre>"}},
		"an indented block":           {"    ---", []string{"<pre tabindex=\"0\"><code>---\n</code></pre>"}},
		"a list and a quote":          {"- a\n\n  ---\n\n> ---", []string{"<ul>\n<li>\n<p>a</p>\n<hr>\n</li>\n</ul>\n<blockquote>\n<hr>\n</blockquote>"}},
		"a comment":                   {"a\n\n<!-- b\n\n---\n\nc -->\n\nd", []string{"<p>a</p>\n<p>d</p>"}},
		"asterisks and underscores":   {"a\n\n***\n\nb\n\n___\n\nc", []string{"<p>a</p>\n<hr>\n<p>b</p>\n<hr>\n<p>c</p>"}},
		"a definition on another one": {"[a]\n\n---\n\n[a]: http://b.c", []string{`<p><a rel="noreferrer" href="http://b.c">a</a></p>`, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := drawn(t, c.deck); !slices.Equal(got, c.want) {
				t.Errorf("the slides of %q are %q, want %q", c.deck, got, c.want)
			}
		})
	}
}

func TestTheHeadsSettingsArentShown(t *testing.T) {
	for name, head := range map[string]string{
		"Marp's":            "---\nmarp: true\ntheme: default\n---\n",
		"CRLF":              "---\r\nmarp: true\r\n---\r\n",
		"a byte order mark": "\xef\xbb\xbf---\nmarp: true\n---\n",
		"every kind": "--- \n# a comment\n\"title\": A: b\nstyle: |\n  section {\n    color: red;\n  }\n\n  h1 { margin: 0 }\n" +
			"tags:\n- a\n-\n- b\nempty:\n--- \n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := drawn(t, head+"\na\n\n---\n\nb"); !slices.Equal(got, []string{"<p>a</p>", "<p>b</p>"}) {
				t.Errorf("the slides are %q, want a and b alone", got)
			}
		})
	}
}

func TestWhatIsntTheHeadsSettingsIsShown(t *testing.T) {
	for name, c := range map[string]struct {
		deck string
		want []string
	}{
		"after a blank line":     {"---\n\nnote: a\n\n---\n\nb", []string{"", "<p>note: a</p>", "<p>b</p>"}},
		"a heading alone":        {"---\n# a\n---\nb", []string{"", "<h1>a</h1>", "<p>b</p>"}},
		"a sentence":             {"---\na: b\nsome words\n\n---\nb", []string{"", "<p>a: b\nsome words</p>", "<p>b</p>"}},
		"a key of several words": {"---\nnote to self: a\n\n---\nb", []string{"", "<p>note to self: a</p>", "<p>b</p>"}},
		"never closed":           {"---\na: b", []string{"", "<p>a: b</p>"}},
		"not at the top":         {"a\n\n---\nb: c\n\n---\nd", []string{"<p>a</p>", "<p>b: c</p>", "<p>d</p>"}},
		"later settings":         {"---\na: b\n---\n---\n\nc", []string{"", "<p>c</p>"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := drawn(t, c.deck); !slices.Equal(got, c.want) {
				t.Errorf("the slides of %q are %q, want %q", c.deck, got, c.want)
			}
		})
	}
}

func TestGitHubsMarkdownIsDrawn(t *testing.T) {
	for name, c := range map[string]struct{ deck, want string }{
		"a table":        {"|a|b|\n|-|-:|\n|c|\n", "<div class=\"table\" role=\"group\" aria-label=\"Table\" tabindex=\"0\"><table>\n<thead>\n<tr>\n<th>a</th>\n<th style=\"text-align:right\">b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>c</td>\n<td></td>\n</tr>\n</tbody>\n</table></div>"},
		"strikethrough":  {"~~a~~", "<p><del>a</del></p>"},
		"a task list":    {"- [x] a\n- [ ] b", "<ul>\n<li><input checked=\"\" disabled=\"\" type=\"checkbox\"> a</li>\n<li><input disabled=\"\" type=\"checkbox\"> b</li>\n</ul>"},
		"a bare link":    {"see https://a.b/c.", `<p>see <a rel="noreferrer" href="https://a.b/c">https://a.b/c</a>.</p>`},
		"a bare host":    {"www.a.b", `<p><a rel="noreferrer" href="http://www.a.b">www.a.b</a></p>`},
		"a bare email":   {"a@b.cd", `<p><a rel="noreferrer" href="mailto:a@b.cd">a@b.cd</a></p>`},
		"a pipe in code": {"|a|\n|-|\n|`b\\|c`|", "<div class=\"table\" role=\"group\" aria-label=\"Table\" tabindex=\"0\"><table>\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td><code>b|c</code></td>\n</tr>\n</tbody>\n</table></div>"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := drawn(t, c.deck); !slices.Equal(got, []string{c.want}) {
				t.Errorf("%q is drawn as %q, want %q", c.deck, got, c.want)
			}
		})
	}
}

func TestThePageIsWholeAndLabelsItsSlides(t *testing.T) {
	page := show(t, "Intro\n\n---\n\n### Q&A <b> `x`\n\n# Later\n\n---\n\nc")
	if !strings.HasPrefix(page, "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n") || !strings.HasSuffix(page, "</body>\n</html>\n") {
		t.Errorf("the page isn't a whole document: %.80q ... %q", page, page[len(page)-30:])
	}
	for _, want := range []string{"<title>Q&amp;A &lt;b&gt; x</title>", "<h3>Q&amp;A", "<h1>Later</h1>"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	matches := content.FindAllStringSubmatch(page, -1)
	if len(matches) != 3 {
		t.Fatalf("the page has %d slides, want 3", len(matches))
	}
	for i, match := range matches {
		if want := fmt.Sprintf("Slide %d of 3", i+1); match[1] != want {
			t.Errorf("slide %d is labelled %q, want %q", i+1, match[1], want)
		}
	}
	if !strings.Contains(show(t, "# `&lt;` &lt; &amp;lt;"), "<title>&amp;lt; &lt; &amp;lt;</title>") {
		t.Error("a title doesn't read as its heading does")
	}
	if !strings.Contains(show(t, "no heading"), "<title>Slides</title>") {
		t.Error("a deck with no heading has no title of its own")
	}
}

func TestADeckWithNoContentIsRefused(t *testing.T) {
	for _, deck := range []string{"", " \n\t\r\n", "\xef\xbb\xbf", "---\nmarp: true\n---\n", "---\n\n---\n", "***", "#", "-\n- ", "<!-- notes -->", "[a]: http://b.c", "```\n```"} {
		refused(t, deck, "the deck has no content")
	}
	for _, deck := range []string{"a", "![](" + pixel + ")", "    a", "<b>", "<!-- never closed", "<http://a.b>", "`a`"} {
		if _, err := slides.Type().Check([]byte(deck)); err != nil {
			t.Errorf("Check(%q) = %v, want it taken", deck, err)
		}
	}
}

func TestADeckThatIsTooLongOrNotTextIsRefused(t *testing.T) {
	most := strings.Repeat("a", 500_000)
	if _, err := slides.Type().Check([]byte(most)); err != nil {
		t.Errorf("a deck of 500,000 bytes: %v", err)
	}
	refused(t, most+"a", "500001 bytes, more than the 500000 (500 kB)")
	refused(t, "a\xff", "isn't valid UTF-8")
	show(t, "a"+strings.Repeat("\n\n---", 499))
	refused(t, "a"+strings.Repeat("\n\n---", 500), "501 slides, more than the 500")
}

func TestTheNoteNamesTheImagesThatWontShow(t *testing.T) {
	long := "http://a.b/" + strings.Repeat("é", 100)
	for name, c := range map[string]struct{ deck, note string }{
		"none":          {"![a](" + pixel + ") ![b](DATA:image/png,x) [c](d.png) `![e](f.png)`", ""},
		"one, twice":    {"![a](b.png) ![c](b.png)", `Expect this image not to show when the file is opened: "b.png". Put each image inside the file, as a data: URL of an image type, and save it again.`},
		"a reference":   {"![a]\n\n---\n\n[a]: /b.png", `"/b.png"`},
		"another type":  {"![a](data:text/html,b)", `"data:text/html,b"`},
		"many":          {"![](1) ![](2) ![](3) ![](4) ![](5) ![](6) ![](7)", `these images not to show when the file is opened: "1", "2", "3", "4", "5", and 2 more. `},
		"a long one":    {"![a](" + long + ")", `opened: "http://a.b/` + strings.Repeat("é", 54) + `…". `},
		"an unsafe one": {"![a](<b\u202e\x1b\"c>)", `"b\u202e\x1b\"c"`},
	} {
		t.Run(name, func(t *testing.T) {
			note, err := slides.Type().Check([]byte(c.deck))
			if err != nil || !strings.Contains(note, c.note) || c.note == "" && note != "" {
				t.Errorf("Check(%.60q) = %q, %v, want a note with %q", c.deck, note, err, c.note)
			}
		})
	}
}

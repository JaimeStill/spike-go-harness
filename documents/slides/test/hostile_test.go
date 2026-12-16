package slides_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/documents/slides"
)

var (
	tag       = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9]*)`)
	quoted    = regexp.MustCompile(`="[^"]*"`)
	attribute = regexp.MustCompile(`<[^>]*\s(on[a-z]+|srcset|target|ping)=`)
	address   = regexp.MustCompile(`(?:href|src)="([^"]*)"`)
	plainTags = []string{"a", "blockquote", "body", "code", "del", "div", "em", "h1", "h2", "head", "hr", "html", "img", "input", "li", "main",
		"meta", "p", "pre", "section", "span", "strong", "style", "table", "tbody", "td", "th", "thead", "title", "tr", "ul"}
)

func TestHTMLShowsAsTextAndCommentsDont(t *testing.T) {
	for name, c := range map[string]struct{ deck, want string }{
		"a block":            {"<script>alert(1)</script>", `<p class="html">&lt;script&gt;alert(1)&lt;/script&gt;</p>`},
		"inline":             {"a <b onclick=x>c</b>", `<p>a &lt;b onclick=x&gt;c&lt;/b&gt;</p>`},
		"a comment":          {"a <!-- b\nc --> d", "<p>a  d</p>"},
		"a comment block":    {"<!-- a --> b <!-- c -->", `<p class="html">b</p>`},
		"notes below a line": {"a\n<!--\nb\n\nc\n-->\n", "<p>a</p>"},
		"a short comment":    {"a <!--> b", "<p>a  b</p>"},
		"an open one":        {"a <!-- b", "<p>a &lt;!-- b</p>"},
		"an open block":      {"<!-- a\n\n---\n\nb", "<p class=\"html\">&lt;!-- a\n\n---\n\nb</p>"},
		"made of comments":   {"<<!-- -->script><!-- -->", "<p>&lt;script&gt;</p>"},
		"block of comments":  {"<div><<!-- -->script>", `<p class="html">&lt;div&gt;&lt;script&gt;</p>`},
		"in code":            {"`<!-- a -->`", "<p><code>&lt;!-- a --&gt;</code></p>"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := drawn(t, c.deck); !slices.Equal(got, []string{c.want}) {
				t.Errorf("%q is drawn as %q, want %q", c.deck, got, c.want)
			}
		})
	}
}

func TestOnlyWebAndMailLinksAreFollowed(t *testing.T) {
	for _, deck := range []string{
		"[a](javascript:alert(1))", "[a](JavaScript:alert(1))", "[a](java&#115;cript:alert(1))", "[a](javascript&colon;alert(1))", "[a](<java\tscript:alert(1)>)",
		"[a](data:text/html,b)", "[a](vbscript:b)", "[a](file:///b)", "[a](ftp://b.c)", "[a](//b.c)", "[a](/b)", "[a](b.md)", "[a](#b)", "[a](?b)", "[a]()",
		"[a](https:b)", "[a](&#1;https://b.c)", "[a][b]\n\n[b]: javascript:c", "[![a](b)](javascript:c)",
	} {
		if got := drawn(t, deck); len(got) != 1 || strings.Contains(got[0], "<a") || !strings.Contains(got[0], "a") {
			t.Errorf("%q is drawn as %q, want its text with no link", deck, got)
		}
	}
	for deck, want := range map[string]string{
		"<javascript:a>":                       "<p>javascript:a</p>",
		"ftp://a.bc/d":                         "<p>ftp://a.bc/d</p>",
		"[a](HTTPS://b.c/?d=1&e=\"f\" 'g\"h')": `<p><a rel="noreferrer" href="HTTPS://b.c/?d=1&amp;e=%22f%22" title="g&quot;h">a</a></p>`,
		"[a](mailto:b@c.d)":                    `<p><a rel="noreferrer" href="mailto:b@c.d">a</a></p>`,
		"<http://a.b/'\">":                     `<p><a rel="noreferrer" href="http://a.b/'%22">http://a.b/'&quot;</a></p>`,
	} {
		if got := drawn(t, deck); !slices.Equal(got, []string{want}) {
			t.Errorf("%q is drawn as %q, want %q", deck, got, want)
		}
	}
}

func TestOnlyDataImagesShow(t *testing.T) {
	for deck, want := range map[string]string{
		"![a *b* \"c\"](" + pixel + " 'd')": `<p><img src="` + pixel + `" alt="a b &quot;c&quot;" title="d"></p>`,
		"![a <b>](https://c.d/e.png)":       `<p><span class="missing">Image not shown: a &lt;b&gt;</span></p>`,
		"![](a.png)":                        `<p><span class="missing">Image not shown</span></p>`,
		"![a](data:text/html,b)":            `<p><span class="missing">Image not shown: a</span></p>`,
		"![a](blob:b)":                      `<p><span class="missing">Image not shown: a</span></p>`,
	} {
		if got := drawn(t, deck); !slices.Equal(got, []string{want}) {
			t.Errorf("%q is drawn as %q, want %q", deck, got, want)
		}
	}
}

func TestThePageHasNoScriptAndLoadsNothing(t *testing.T) {
	page := show(t, "---\ntitle: </title><script>\n---\n# </title><script>a</script>\n\n<img src=http://a.b onerror=c>\n\n<link rel=stylesheet href=http://a.b>\n\n"+
		"</style></section><iframe src=http://a.b>\n\n```</code><script>\n</pre><script>\n```\n\n"+
		"[a](http://b.c/\"onclick=d) [e](http://b.c 'f\" onclick=\"g') ![h\" onerror=\"i](data:image/png,\"onerror=j) ![k](http://b.c)\n\n"+
		"|</td><script>|\n|-|\n|<script>|\n\n- [ ] l\n\n> *m* **n** ~~o~~")
	for _, match := range tag.FindAllStringSubmatch(page, -1) {
		if !slices.Contains(plainTags, match[1]) {
			t.Errorf("the page has a %s element", match[1])
		}
	}
	if found := attribute.FindString(quoted.ReplaceAllString(page, "=")); found != "" {
		t.Errorf("the page has an attribute that could run or load: %s", found)
	}
	for _, match := range address.FindAllStringSubmatch(page, -1) {
		if !strings.HasPrefix(match[1], "http://b.c") && !strings.HasPrefix(match[1], "data:image/") {
			t.Errorf("the page names the address %q", match[1])
		}
	}
	style := page[strings.Index(page, "<style>"):strings.Index(page, "</style>")]
	if strings.Contains(style, "url(") || strings.Contains(style, "@import") {
		t.Error("the page's style loads something")
	}
	policy := `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">`
	if at := strings.Index(page, policy); at < 0 || at > strings.Index(page, "<title>") {
		t.Error("the page's policy isn't before all that it governs")
	}
}

func fill(unit string) string { return strings.Repeat(unit, 500_000/len(unit)) }

func paragraphs(unit string, n int) string { return fill(strings.Repeat(unit, n) + "\n\n") }

func inTime(t *testing.T, deck string) (page []byte, err error) {
	t.Helper()
	start := time.Now()
	page, err = slides.Type().Show([]byte(deck))
	if took := time.Since(start); took > time.Minute {
		t.Errorf("%.40q took %v to draw", deck, took)
	}
	if len(page) > 5_200_000 {
		t.Errorf("%.40q is drawn as %d bytes", deck, len(page))
	}
	return page, err
}

func TestAHostileDeckIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ deck, says string }{
		"marks that never match":    {fill("*a_ "), "more than 1000 marks"},
		"brackets":                  {fill("["), "more than 1000 marks"},
		"links never closed":        {fill("[a](<b"), "more than 1000 marks"},
		"comments never closed":     {fill("a<!--"), "more than 1000 marks"},
		"addresses never finished":  {fill("a_"), "more than 1000 marks"},
		"marks over many lines":     {strings.Repeat("\\``` ", 900) + strings.Repeat("a\n", 240_000), "paragraphs of many lines"},
		"quotes within quotes":      {fill(">"), "nest more than 20 deep"},
		"lists within lists":        {strings.Repeat("- ", 1000) + "a" + strings.Repeat("\n", 100_000), "nest more than 20 deep"},
		"lists again and again":     {fill(strings.Repeat("- ", 21) + "a\n"), "nest more than 20 deep"},
		"definitions":               {fill("[a]:b\n"), "more than 1000 link definitions"},
		"a wide table, short rows":  {strings.Repeat("|a", 80_000) + "\n" + strings.Repeat("|-", 80_000) + "\n" + strings.Repeat("|\n", 80_000), "more than 50000 cells"},
		"a wide table, lower down":  {"a\n|:-:-|\n" + strings.Repeat("|a", 1000) + "\n" + strings.Repeat("|-", 1000) + "\n" + strings.Repeat("|\n", 100), "more than 50000 cells"},
		"many tables":               {fill("|a|b|\n|-|-|\n|c|d|\n\n"), "more than 50000 cells"},
		"escaped pipes":             {"|a|\n|-|\n" + strings.Repeat("|`a\\|b`|\n", 48_000), "more than 1000 escaped pipes"},
		"a long address, repeated":  {"[a]: http://" + strings.Repeat("b", 400_000) + "\n\n" + strings.Repeat("[a]\n\n", 19_000), "over 5 MB"},
		"a long image, repeated":    {"[a]: data:image/png," + strings.Repeat("b", 400_000) + "\n\n" + strings.Repeat("![a]\n\n", 16_000), "over 5 MB"},
		"a missing image, repeated": {"[a]: " + strings.Repeat("b", 400_000) + "\n\n" + strings.Repeat("![a]\n\n", 16_000), "over 5 MB"},
		"quotes, again and again":   {fill(strings.Repeat(">", 40) + "a\n\n"), "over 5 MB"},
		"slides":                    {"a\n\n" + fill("---\n")[:490_000], "more than the 500"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := inTime(t, c.deck); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("Show = %v, want an error saying %q", err, c.says)
			}
		})
	}
}

func TestADenseDeckIsDrawnInTime(t *testing.T) {
	for name, deck := range map[string]string{
		"marks that never match": paragraphs("*a_ ", 450),
		"nested emphasis":        fill(strings.Repeat("*a ", 450) + strings.Repeat("a* ", 450) + "\n\n"),
		"brackets":               fill(strings.Repeat("[", 500) + strings.Repeat("]", 500) + "\n\n"),
		"links never closed":     paragraphs("[a](", 330),
		"backquotes":             fill("`a``b```c````d`````e\n\n"),
		"deep lists":             strings.Repeat("- ", 20) + "a\n" + strings.Repeat("\n", 499_000),
		"HTML":                   fill("<a a\n\n"),
		"quotation marks":        fill(`"`),
		"NUL":                    fill("\x00"),
		"bare links":             fill("www.a.b "),
		"a table":                "|a|b|\n|-|-|\n" + strings.Repeat("|a|b|\n", 24_000),
		"definitions":            "a\n\n" + fill(strings.Repeat("[a]:b\n", 900) + "\n")[:490_000],
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := inTime(t, deck); err != nil {
				t.Errorf("Show = %v, want a page", err)
			}
		})
	}
}

func TestAMostNestedListIsDrawn(t *testing.T) {
	if got := drawn(t, strings.Repeat("- ", 19)+"a"); len(got) != 1 || strings.Count(got[0], "<ul>") != 19 {
		t.Errorf("19 lists within each other are drawn as %.200q", got)
	}
}

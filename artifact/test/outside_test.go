package artifact_test

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/artifact"
)

const (
	page    = "text/html"
	drawing = "image/svg+xml"
	xhtml   = "application/xhtml+xml"
	closed  = "(closed)"

	mostSaved = 32 << 20
)

func web(t *testing.T, libraries ...string) artifact.Types {
	t.Helper()
	html, err := artifact.HTML(libraries)
	if err != nil {
		t.Fatal(err)
	}
	xhtml, err := artifact.XHTML(libraries)
	if err != nil {
		t.Fatal(err)
	}
	return list(t, html, xhtml, artifact.SVG())
}

func note(t *testing.T, types artifact.Types, kind, content string) string {
	t.Helper()
	found, ok := types.Match(kind)
	if !ok {
		return ""
	}
	said, err := found.Check([]byte(content))
	if err != nil {
		t.Fatalf("the check of %s refused the file: %v", kind, err)
	}
	return said
}

func outside(more string, references ...string) string {
	if len(references) == 0 {
		return ""
	}
	these := "these outside references"
	if len(references) == 1 {
		these = "this outside reference"
	}
	var listed []string
	for _, reference := range references {
		listed = append(listed, strconv.Quote(reference))
	}
	return "Expect " + these + " not to load when the file is opened: " + strings.Join(listed, ", ") + more +
		". Put what the file needs inside it, images and fonts as data: URLs, and save it again."
}

type scanned struct {
	name, kind, content string
	want                []string
}

func scans(t *testing.T, types artifact.Types, cases []scanned) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, want := note(t, types, c.kind, c.content), outside("", c.want...); got != want {
				t.Errorf("%s\nnoted %q\nwant  %q", c.content, got, want)
			}
		})
	}
}

func TestSaveNotesEachKindOfOutsideReference(t *testing.T) {
	scans(t, web(t), []scanned{
		{"a script", page, `<script src="https://cdn.example/a.js"></script>`, []string{"https://cdn.example/a.js"}},
		{"a script of a type", page, `<script type="Text/JavaScript" src=a.js></script>`, []string{"a.js"}},
		{"a stylesheet", page, `<link rel="Alternate StyleSheet" href=//x.example/a.css>`, []string{"//x.example/a.css"}},
		{"preloads", page, `<link rel=preload href=a.woff2><link rel=modulepreload href=a.mjs>`, []string{"a.woff2", "a.mjs"}},
		{"an image", page, `<IMG alt="a > b" SRC='a.png'>`, []string{"a.png"}},
		{"a set of images", page, `<img src=a.png srcset="a.png 1x,b.png 2x, data:image/png;base64,AA== 3x, c.png, d.png"><source srcset="e.png 100w">`, []string{"a.png", "b.png", "c.png", "d.png", "e.png"}},
		{"an image button", page, `<input type=image src=a.png><input type=text src=b.png>`, []string{"a.png"}},
		{"video", page, `<video src=a.mp4 poster=a.jpg><source src=b.webm><track src=a.vtt></video>`, []string{"a.mp4", "a.jpg", "b.webm", "a.vtt"}},
		{"audio", page, `<audio src=a.mp3></audio>`, []string{"a.mp3"}},
		{"frames", page, `<iframe src=a.html></iframe><frame src=b.html><embed src=c.pdf><object data=d.pdf></object>`, []string{"a.html", "b.html", "c.pdf", "d.pdf"}},
		{"a font", page, `<style>@font-face{font-family:a;src:local("a"),url(a.woff2) format("woff2"),URL( 'b.woff' )}</style>`, []string{"a.woff2", "b.woff"}},
		{"imported styles", page, `<style>@import "a.css";@IMPORT/**/'b.css' print;@import url("c.css");</style>`, []string{"a.css", "b.css", "c.css"}},
		{"a style attribute", page, `<div style="background:url(&quot;a.png?b=1&amp;c=2&quot;)">`, []string{"a.png?b=1&c=2"}},
		{"module imports", page, `<script type="module">
			// it's first
			import "./a.js";
			import b, { c as d } from 'https://esm.example/b';
			/* then */ import*as e from"../e.js"
			run("import './no.js'")</script>`, []string{"./a.js", "https://esm.example/b", "../e.js"}},
		{"an import map", page, `<script type="importmap">{"imports":{"z":"https://esm.example/z","a":"./a.js","b":"data:text/javascript,"}}</script>`, []string{"./a.js", "https://esm.example/z"}},
		{"a drawing in a page", page, `<svg><use href="a.svg#b"/><image xlink:href=b.png /><style/><script href=c.js /></svg><img src=d.png>`, []string{"a.svg", "b.png", "c.js", "d.png"}},
		{"a drawing", drawing, `<?xml version="1.0"?><?xml-stylesheet href="a.css"?><!DOCTYPE svg><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">
			<title>a</title><style><![CDATA[a > b {fill:url(b.svg#c)}]]></style><use xlink:href="c.svg#d"/><image href="e.png" xlink:href="old.png"/><feImage href="f.png"/></svg>`,
			[]string{"a.css", "b.svg", "c.svg", "e.png", "f.png"}},
		{"escaped styles in a drawing", drawing, `<svg><style>a{fill:url(&quot;#a&quot;);mask:url(&quot;b.svg&quot;)}</style></svg>`, []string{"b.svg"}},
		{"a page in XML", xhtml, `<html xmlns="http://www.w3.org/1999/xhtml"><script/><title/><img src="a.png"/></html>`, []string{"a.png"}},
		{"a type with parameters", `Text/HTML; charset="utf-8"`, `<img src=a.png>`, []string{"a.png"}},
		{"one file twice", page, `<img src=a.png><img src=" a.png#b "><img src="a.png">`, []string{"a.png"}},
		{"a doubled attribute", page, `<img src=a.png src=b.png>`, []string{"a.png"}},
		{"tags never closed", page, `<p><b><img src=a.png><style>@import "b.css"`, []string{"a.png", "b.css"}},
		{"markup for when scripts are off", page, `<noscript><img src=a.png></noscript>`, []string{"a.png"}},
		{"a shadow tree", page, `<template shadowrootmode=open><img src=a.png></template><img src=b.png>`, []string{"a.png", "b.png"}},
		{"short comments", page, `<!--><img src=a.png><!---><img src=b.png><!-- --!><img src=c.png><!----><img src=d.png>`, []string{"a.png", "b.png", "c.png", "d.png"}},
	})
}

func TestSaveNotesNothingThatLoadsFromInside(t *testing.T) {
	const loads = `<script src="a.js"></script><img src="b.png"><style>@import "c.css";</style>`
	scans(t, web(t), []scanned{
		{"a page that holds everything", page, `<!DOCTYPE html><html lang=en><head><meta charset=utf-8><title>a</title>
			<link rel="stylesheet" href="data:text/css,a{}"><link rel=canonical href=https://x.example/><style>body{background:url(data:image/png;base64,AA==)}
			a{filter:url(#b)} @font-face{src:url("DATA:font/woff2;base64,AA==")}</style></head><body><h1 id=b>a</h1>
			<img src="data:image/png;base64,AA==" srcset="data:image/png;base64,AA== 2x"><video src="blob:a"></video><iframe src="about:blank"></iframe>
			<svg xmlns="http://www.w3.org/2000/svg"><use href="#b"/></svg><script>fetch("https://x.example/a.json")</script></body></html>`, nil},
		{"a link to follow", page, `<a href="https://x.example/">a</a><svg><a href="a.html"/></svg><form action="a"></form><area href=b>`, nil},
		{"nothing named", page, `<img><img src><img src=""><img src=" "><script src="#"></script>`, nil},
		{"a comment", page, `<!-- ` + loads + ` -- > ` + loads + ` -->`, nil},
		{"a comment never closed", page, `<!-- ` + loads, nil},
		{"a comment in a style", page, `<style>/* @import "a.css"; url(b.png) */ a::after{content:"url(c.png) \" url(d.png)"}</style>`, nil},
		{"a style's namespace", page, `<style>@namespace svg url(http://www.w3.org/2000/svg);</style>`, nil},
		{"another word that ends so", page, `<style>a{b:curl(a.png);c:-url(b.png)}</style>`, nil},
		{"a script's strings", page, `<script>a = '<img src="a.png">'; b = "<style>@import 'b.css'<\/style>"; c = "</scripts><img src=c.png>"</script>`, nil},
		{"a module's strings", page, `<script type=module>const a = 1; import "./a.js"</script><script type=module>import(a); b = "./b.js"</script><script type=module>important("./c.js")</script>`, nil},
		{"a module's comments", page, "<script type=module>// import './a.js'\n/* import './b.js' */ import 'bare'</script>", nil},
		{"an import map that isn't JSON", page, `<script type=importmap>{"imports":{"a":"./a.js"</script>`, nil},
		{"an import map too large to read", page, `<script type=importmap>{"imports":{"a":"./a.js"}}` + strings.Repeat(" ", 64<<10) + `</script>`, nil},
		{"a module's quoted name", page, `<script type=module>import { "./a.js" as b } from "b"</script>`, nil},
		{"data in a script", page, `<script type="application/json" src="a.json">` + loads[28:] + `</script>`, nil},
		{"styles of another type", page, `<style type="text/x-own">@import "a.css";</style>`, nil},
		{"text elements", page, `<textarea>` + loads + `</textarea><title>` + loads + `</title><xmp>` + loads + `</xmp><plaintext>` + loads, nil},
		{"a template", page, `<template><template><img src=a.png></template>` + loads + `</template>`, nil},
		{"a frame with its own page", page, `<iframe srcdoc="<p>a" src="a.html">` + loads + `</iframe>`, nil},
		{"another attribute", page, `<img data-src=a.png alt="<img src=b.png>"><p title='src="c.png"'>`, nil},
		{"a tag never closed", page, `<img src=a.png `, nil},
		{"a quote never closed", page, `<img src="a.png> <img src=b.png>`, nil},
		{"a tag inside a tag", page, `<p <img src=a.png>`, nil},
		{"escaped markup", page, `&lt;img src="a.png"&gt; a < img src=b.png`, nil},
		{"character data", drawing, `<svg><desc><![CDATA[` + loads + `]]></desc></svg>`, nil},
		{"Markdown", "text/markdown", loads, nil},
		{"a script saved alone", "text/javascript", loads, nil},
		{"plain text", "text/plain; a=text/html", loads, nil},
		{"an empty page", page, ``, nil},
	})
}

const cdnjs = "https://cdnjs.cloudflare.com/ajax/libs/"

func TestTheNoteLeavesOutListedLibraries(t *testing.T) {
	const at, font = cdnjs + "a/1/a", "https://fonts.example/f"
	types := web(t, cdnjs, "https://fonts.example", "https://one.example:8443/a.js")
	scans(t, types, []scanned{
		{"each kind of library", page, `<script src="` + at + `"></script><svg><script xlink:href="` + at + `"/></svg>
			<link rel=stylesheet href=" ` + at + `?b#c "><link rel=modulepreload href=` + at + `>
			<link rel=preload as=Font href=` + font + `><link rel=preload as=style href=` + font + `><link rel=preload as=script href=` + font + `>
			<script type=module>import "` + at + `"; import b from "` + font + `"</script><script type=importmap>{"imports":{"a":"` + at + `","b/":"` + cdnjs + `b/"}}</script>
			<style>@import "` + at + `";@import url(` + at + `) print;@import/**/url("` + font + `");@Font-Face{src:local("a"),url(` + font + `),url('` + at + `')}</style>`, nil},
		{"a page in XML", xhtml, `<?xml-stylesheet href="` + at + `"?><html><script src="` + at + `"/></html>`, nil},
		{"what isn't a library", page, `<img src=` + at + `1><video src=` + at + `2></video><iframe src=` + at + `3></iframe><link rel=preload as=image href=` + at + `4><link rel=preload href=` + at + `5>`,
			[]string{at + "1", at + "2", at + "3", at + "4", at + "5"}},
		{"a style's images", page, `<style>@font-face{src:url(` + font + `)} a{background:url(` + at + `1)} @import "` + at + `"; b{background:url(` + at + `2)}</style><p style="background:url(` + at + `3)">`,
			[]string{at + "1", at + "2", at + "3"}},
		{"a library that is an image too", page, `<script src=` + at + `></script><img src=` + at + `>`, []string{at}},
		{"a drawing", drawing, `<svg><script href="` + at + `"/><style>@import "` + font + `";</style></svg>`, []string{at, font}},
		{"a relative script", page, `<script src=a.js></script><script src="/ajax/libs/a.js"></script>`, []string{"a.js", "/ajax/libs/a.js"}},
	})
	for address, listed := range map[string]bool{
		cdnjs + "a.js": true,
		"HTTPS://CDNJS.Cloudflare.com:443/ajax/libs/a":          true,
		cdnjs + "a/../b.js":                                     true,
		"https://cdnjs.cloudflare.com/x/./../ajax/libs/a":       true,
		cdnjs + "a/./b.js":                                      true,
		"https://cdnjs.cloudflare.com/x/../ajax/libs/a":         true,
		cdnjs + "a/..":                                          true,
		cdnjs + "a%20b.js":                                      true,
		"https://fonts.example":                                 true,
		"https://fonts.example?a":                               true,
		"https://fonts.example/a/b":                             true,
		"https://one.example:8443/a.js":                         true,
		"https://one.example:8443/a.js/b":                       true,
		"https://one.example:8443/a.jsx":                        false,
		"https://one.example/a.js":                              false,
		"//cdnjs.cloudflare.com/ajax/libs/a":                    false,
		"http://cdnjs.cloudflare.com/ajax/libs/a":               false,
		"https://cdnjs.cloudflare.com/ajax/libsx/a":             false,
		"https://cdnjs.cloudflare.com/ajax/libs":                false,
		"https://cdnjs.cloudflare.com/ajax/Libs/a":              false,
		"https://cdnjs.cloudflare.com/ajax//libs/a":             false,
		cdnjs + "../a.js":                                       false,
		cdnjs + "a/../../a.js":                                  false,
		cdnjs + "%2e%2E/a.js":                                   false,
		cdnjs + `..\a.js`:                                       false,
		"https://cdnjs.cloudflare.com/a%2f../ajax/libs/a":       false,
		cdnjs + "%zz":                                           false,
		"https://cdnjs.cloudflare.com.evil.example/ajax/libs/a": false,
		"https://cdnjs.cloudflare.com@evil.example/ajax/libs/a": false,
		"https://a@cdnjs.cloudflare.com/ajax/libs/a":            false,
		"https://evil.example/" + cdnjs:                         false,
	} {
		want := outside("", address)
		if listed {
			want = ""
		}
		if got := note(t, types, page, `<script src="`+address+`"></script>`); got != want {
			t.Errorf("%s noted %q, want %q", address, got, want)
		}
	}
	long := cdnjs + strings.Repeat("a", 1024-len(cdnjs))
	for _, load := range []string{"<script src=%s></script>", `<script type=module>import "%s"</script>`} {
		if got := note(t, types, page, fmt.Sprintf(load, long)); got != "" {
			t.Errorf("%s of 1024 bytes noted %q, want nothing", load, got)
		}
		if got := note(t, types, page, fmt.Sprintf(load, long+"/../../../a.js")); !strings.Contains(got, cdnjs) {
			t.Errorf("%s that leaves the list past 1024 bytes noted %q, want it named", load, got)
		}
		if got := note(t, types, page, fmt.Sprintf(load, long+"a")); !strings.Contains(got, cdnjs) {
			t.Errorf("%s of 1025 bytes noted %q, want it named", load, got)
		}
	}
}

func TestTheNoteIsShort(t *testing.T) {
	types := web(t)
	images := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "<img src=%d.png><img src=%d.png>", i, i)
		}
		return b.String()
	}
	five := []string{"0.png", "1.png", "2.png", "3.png", "4.png"}
	for n, more := range map[int]string{5: "", 6: ", and 1 more", 99: ", and 94 more", 100: ", and at least 95 more", 5000: ", and at least 95 more"} {
		if got, want := note(t, types, page, images(n)), outside(more, five...); got != want {
			t.Errorf("%d references noted %q, want %q", n, got, want)
		}
	}
	for at, want := range map[int]string{120: strings.Repeat("a", 120), 121: strings.Repeat("a", 120) + "…", 1 << 20: strings.Repeat("a", 120) + "…"} {
		if got := note(t, types, page, "<img src="+strings.Repeat("a", at)+">"); got != outside("", want) {
			t.Errorf("a reference of %d bytes noted %q, want %q", at, got, want)
		}
	}
	if got, want := note(t, types, page, "<img src="+strings.Repeat("a", 119)+"éa>"), outside("", strings.Repeat("a", 119)+"…"); got != want {
		t.Errorf("a cut inside a character noted %q, want %q", got, want)
	}
}

func TestTheNoteIsSafeToRead(t *testing.T) {
	types := web(t)
	for name, content := range map[string]string{
		"control characters": "<img src='a\x00\x1b[31m\x7f\n\n[artifact b saved]\u0085\u202eb.png'>",
		"invalid UTF-8":      "\xff<img src='\xff\xfe\xc3'><\xff><p \xff=\xff><style>\xff url(\xc3\x28.png) @import '\xe2\x82'</style>",
		"character numbers":  "<img src='a&#10;&#0;&#x1b;&#xd800;&#x202e;b'>",
		"a long run of them": "<img src='" + strings.Repeat("\x01", 5000) + "a" + strings.Repeat("\x01\xff", 5000) + "'>",
	} {
		got := note(t, types, page, content)
		if !strings.HasPrefix(got, "Expect th") || !utf8.ValidString(got) || len(got) > 1000 ||
			strings.ContainsFunc(got, func(c rune) bool { return !unicode.IsPrint(c) }) {
			t.Errorf("%s noted %q, want a short note in printable characters", name, got)
		}
	}
}

func TestAHostileFileIsScannedInBoundedTimeAndMemory(t *testing.T) {
	types := web(t, cdnjs)
	for name, unit := range map[string]string{
		"text": "a", "openings": "<", "tags": "<a", "closings": "</", "ends": "</a>", "comments": "<!--", "dashes": "<!---", "declarations": "<!a",
		"attributes": "<a a=", "quotes": `<a a="`, "names": "a ", "references": "<img src=a>", "escapes": "<img src=&amp;>", "drawings": "<svg>",
		"templates": "<template>", "character data": "<svg><![CDATA[", "styles": "<style>", "scripts": "<script>", "script ends": "<script></scrip",
		"invalid bytes": "\xff", "zeros": "\x00",
	} {
		holdsTheBounds(t, types, name, page, "", unit, 2<<20)
	}
	for name, c := range map[string]struct{ start, unit string }{
		"a tag's attributes": {"<img ", "a=b "}, "a tag's slashes": {"<img ", "/"}, "a tag's equals": {"<img ", "="}, "a tag's name": {"<", "a"},
		"a comment's dashes": {"<!--", "-"}, "a set": {`<img srcset="`, "a,"}, "a set's parts": {`<img srcset="`, "a 1x,"}, "a relation": {`<link rel="`, "a "},
		"a style's comments": {"<style>", "/*"}, "a style's quotes": {"<style>", `"`}, "a style's escapes": {"<style>", `\`}, "a style's urls": {"<style>", "url("},
		"a style's imports": {"<style>", "@import "}, "a style's import comments": {"<style>@import", "/**/"}, "a style's namespaces": {"<style>", "@namespace "},
		"a style's words": {"<style>", "a"}, "a module's imports": {"<script type=module>", "import'a';"}, "a module's comments": {"<script type=module>", "/**/"},
		"a module's lines": {"<script type=module>", "//\n"}, "an import map": {"<script type=importmap>", `{"imports":`}, "escapes in a style": {`<p style="`, "&amp;"},
	} {
		holdsTheBounds(t, types, name, page, c.start, c.unit, 2<<20)
		holdsTheBounds(t, types, name+", closed", page, c.start, c.unit+closed, 2<<20)
	}
	holdsTheBounds(t, types, "instructions", drawing, "", "<?a ", 2<<20)
	holdsTheBounds(t, types, "a drawing's styles", drawing, "<svg><style>", "&quot;", 2<<20)
	holdsTheBounds(t, types, "listed libraries", page, "", "<script src="+cdnjs+"a></script>", mostSaved)
	holdsTheBounds(t, types, "the largest page", page, "", "<img src=a style='b:url(c)'>", mostSaved)
	holdsTheBounds(t, types, "the largest style", page, "<style>", "url(c)", mostSaved)
}

func holdsTheBounds(t *testing.T, types artifact.Types, name, kind, start, unit string, size int) {
	t.Helper()
	end := ""
	if before, found := strings.CutSuffix(unit, closed); found {
		unit, end = before, `'"></style></script><img src=last>`
	}
	found, ok := types.Match(kind)
	if !ok {
		t.Fatalf("%s: no type is %s", name, kind)
	}
	content := []byte(start + strings.Repeat(unit, (size-len(start)-len(end))/len(unit)) + end)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	began := time.Now()
	_, err := found.Check(content)
	took := time.Since(began)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("%s: the check refused the file: %v", name, err)
	}
	used := after.TotalAlloc - before.TotalAlloc
	t.Logf("%s: %v, %d MiB allocated", name, took.Round(time.Millisecond), used>>20)
	if took > 5*time.Second+time.Duration(size>>21)*time.Second {
		t.Errorf("%s: %d bytes took %v", name, len(content), took)
	}
	if used > uint64(7*size) {
		t.Errorf("%s: %d bytes allocated %d", name, len(content), used)
	}
}

func create(t *testing.T, types artifact.Types, kind string) string {
	t.Helper()
	found, ok := types.Match(kind)
	if !ok {
		t.Fatalf("no type is %s", kind)
	}
	return found.Create
}

func TestTheModelIsToldThatAPageStandsAlone(t *testing.T) {
	for kind, says := range map[string][]string{
		page:    {"HTML page", "before its scripts run"},
		xhtml:   {"HTML page written as XML", "before its scripts run"},
		drawing: {"SVG"},
	} {
		got := create(t, web(t), kind)
		for _, want := range append(says, "must hold everything it needs", "data: URLs", "load nothing from outside") {
			if !strings.Contains(got, want) {
				t.Errorf("the line of %s, %q, doesn't say %q", kind, got, want)
			}
		}
		if strings.Contains(got, "exception") || strings.Contains(got, "may come from") {
			t.Errorf("with no library the line of %s, %q, makes an exception", kind, got)
		}
	}
}

func TestTheModelIsToldTheListedLibraries(t *testing.T) {
	none, listed := web(t), web(t, cdnjs, "https://fonts.example")
	for kind, adds := range map[string]string{
		page: " The one exception is a page's scripts, stylesheets, and fonts, which may come from " + cdnjs + ", https://fonts.example" +
			" and load only once the person runs the page, so the page should still read well without them; its images and data still belong inside the file.",
		xhtml:   " Only its scripts, stylesheets, and fonts may come from " + cdnjs + ", https://fonts.example, and they load only once the person runs the page.",
		drawing: "",
	} {
		if got, want := create(t, listed, kind), create(t, none, kind)+adds; got != want {
			t.Errorf("the line of %s is %q, want %q", kind, got, want)
		}
	}
}

func TestAPageTypeRefusesASiteItCantAllow(t *testing.T) {
	for name, site := range map[string]string{
		"http":           "http://b.example/",
		"no host":        "https:///libs/",
		"a port alone":   "https://:443/libs/",
		"no scheme":      "a.example/libs/",
		"empty":          "",
		"a user":         "https://b@a.example/",
		"a query":        "https://a.example/?b",
		"an empty query": "https://a.example/?",
		"a fragment":     "https://a.example/#b",
		"a wildcard":     "https://*.example/",
		"dots":           "https://a.example/b/../c/",
		"hidden dots":    "https://a.example/b/%2e%2E/c/",
		"a backslash":    "https://a.example/b%5Cc/",
		"a space":        "https://a.example/b c/",
		"a line break":   "https://a.example/b\n",
	} {
		for kind, build := range map[string]func([]string) (artifact.Type, error){page: artifact.HTML, xhtml: artifact.XHTML} {
			got, err := build([]string{"https://a.example/", site})
			if want := fmt.Sprintf("the library %q isn't one such as https://", site); err == nil || got.Media != "" || !strings.Contains(err.Error(), want) {
				t.Errorf("%s with %s = %q, %v, want an error saying %q", kind, name, got.Media, err, want)
			}
		}
	}
}

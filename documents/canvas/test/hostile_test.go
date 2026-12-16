package canvas_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/documents/canvas"
)

var (
	tag       = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9]*)`)
	quoted    = regexp.MustCompile(`="[^"]*"`)
	attribute = regexp.MustCompile(`<[^>]*\s(on[a-z]+|srcset|target|ping)=`)
	address   = regexp.MustCompile(`(?:href|src)="([^"]*)"`)
	plainTags = []string{"a", "b", "body", "code", "div", "em", "g", "h1", "head", "html", "img", "li", "main", "meta", "p", "path", "pre", "span",
		"strong", "style", "svg", "title", "ul"}
)

func TestThePageHasNoScriptAndLoadsNothing(t *testing.T) {
	evil := `"'></title></style></div></svg></main><script>alert(1)</script><img src=http://a.b onerror="c">`
	page := show(t, board(t, []fields{
		text(evil, 0, 0, "# "+evil+"\n\n"+evil+"\n\n```\n"+evil+"\n```\n\n[a](http://b.c 'f\" onclick=\"g') ![h\" onerror=\"i](data:image/png,\"j) ![k](http://b.c)"),
		group("g", fields{"label": evil, "background": evil, "color": evil}),
		{"id": "f", "type": "file", "x": 0, "y": 0, "width": 9, "height": 9, "file": evil, "subpath": "#" + evil},
		{"id": "l", "type": "link", "x": 0, "y": 0, "width": 9, "height": 9, "url": "http://b.c/" + evil},
		{"id": "j", "type": "link", "x": 0, "y": 0, "width": 9, "height": 9, "url": "javascript:" + evil},
	}, edge(evil, evil, "g", fields{"label": evil, "color": evil})))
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
	if strings.Contains(quoted.ReplaceAllString(page, "="), "url(") || strings.Contains(page, "@import") {
		t.Error("the page's style loads something")
	}
	policy := `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">`
	if at := strings.Index(page, policy); at < 0 || at > strings.Index(page, "<title>") {
		t.Error("the page's policy isn't before all that it governs")
	}
}

func TestOnlyWebAndMailLinksAreFollowed(t *testing.T) {
	for _, url := range []string{"javascript:alert(1)", " javascript:alert(1)", "data:text/html,b", "file:///b", "//b.c", "b.md", "#b", "", "https:b"} {
		page := show(t, board(t, []fields{{"id": "l", "type": "link", "x": 0, "y": 0, "width": 200, "height": 100, "url": url}}))
		if body := drawnNodes(page)[0].body; strings.Contains(body, "<a") || !strings.Contains(body, url) {
			t.Errorf("%q is drawn as %q, want its text with no link", url, body)
		}
	}
	for _, url := range []string{"http://a.b", "HTTPS://a.b/c", "mailto:a@b.c"} {
		page := show(t, board(t, []fields{{"id": "l", "type": "link", "x": 0, "y": 0, "width": 200, "height": 100, "url": url}}))
		if want := `<a rel="noreferrer" href="` + url + `">` + url + "</a>"; !strings.Contains(page, want) {
			t.Errorf("%q isn't drawn as %q", url, want)
		}
	}
}

func shared(t *testing.T, texts int, unit string) string {
	t.Helper()
	nodes := make([]fields, 0, texts)
	room := (499_000 - 80*texts) / texts
	escaped := len(board(t, []fields{text("", 0, 0, unit)})) - len(board(t, []fields{text("", 0, 0, "")}))
	for i := range texts {
		nodes = append(nodes, text(fmt.Sprint(i), i, i, strings.Repeat(unit, max(1, room/escaped))))
	}
	return board(t, nodes)
}

func star(t *testing.T, hub fields, label string) string {
	t.Helper()
	var edges []fields
	for i := range 1998 {
		edges = append(edges, edge(fmt.Sprint(i), "a", "a", fields{"label": label}))
	}
	return board(t, []fields{hub}, edges...)
}

func inTime(t *testing.T, file string) (page []byte, err error) {
	t.Helper()
	if len(file) > 500_000 {
		t.Fatalf("the board is %d bytes, and would be refused for that", len(file))
	}
	start := time.Now()
	page, err = canvas.Type().Show([]byte(file))
	took := time.Since(start)
	if took > time.Minute {
		t.Errorf("%.80q took %v to draw", file, took)
	}
	if len(page) > 5_000_000 {
		t.Errorf("%.80q is drawn as %d bytes", file, len(page))
	}
	t.Logf("%d bytes drawn as %d in %v", len(file), len(page), took)
	return page, err
}

func TestAHostileBoardIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ file, says string }{
		"marks in one text":         {shared(t, 1, "*a_ "), `node "0" can't be drawn: one paragraph, heading, or table cell has more than 1000 marks`},
		"tables over many texts":    {shared(t, 100, "|a|b|\n|-|-|\n|c|d|\n\n"), "can't be drawn: the tables have more than 50000 cells"},
		"quotes over many texts":    {shared(t, 100, strings.Repeat(">", 40)+"a\n\n"), "can't be drawn: the Markdown draws as a page of over 5 MB"},
		"marks over many lines":     {shared(t, 100, strings.Repeat("\\``` ", 190)+strings.Repeat("a\n", 450)+"\n"), "the paragraphs of many lines have too many marks"},
		"a label that grows":        {star(t, group("a", fields{"label": strings.Repeat("&", 380_000)}), "b"), "the board draws as a page of over 5 MB"},
		"nesting in one of many":    {board(t, []fields{text("a", 0, 0, "b"), text("c", 0, 0, strings.Repeat(">", 1000))}), `node "c" can't be drawn: the lists and quotes nest more than 20 deep`},
		"objects within each other": {`{"nodes":[` + strings.Repeat(`{"a":`, 90_000), "isn't valid JSON"},
		"names again and again":     {`{"nodes":[{` + strings.Repeat(`"a":1,`, 80_000) + `"b":1}]}`, `the field "a" twice`},
		"a great many parts":        {`{"nodes":[` + strings.Repeat("1,", 240_000) + "1]}", "240001 nodes and edges"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := inTime(t, c.file); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("Show = %v, want an error saying %q", err, c.says)
			}
		})
	}
}

func TestADenseBoardIsDrawnInTime(t *testing.T) {
	long := strings.Repeat("é", 100_000)
	for name, file := range map[string]string{
		"2,000 texts of marks":      shared(t, 2000, "*a_ "),
		"texts of marks":            shared(t, 280, strings.Repeat("*a_ ", 420)),
		"nested emphasis":           shared(t, 140, strings.Repeat("*a ", 450)+strings.Repeat("a* ", 450)),
		"brackets":                  shared(t, 480, strings.Repeat("[", 480)+strings.Repeat("]", 480)),
		"bare links":                shared(t, 2000, "www.a.b "),
		"a name in every sentence":  star(t, text("a", 0, 0, "# "+long), ""),
		"an id in every edge":       star(t, with(text("a", 0, 0, ""), fields{}), "b c"),
		"labels that grow":          star(t, text("a", 0, 0, ""), strings.Repeat("&", 150)),
		"an address that grows":     board(t, []fields{{"id": "l", "type": "link", "x": 0, "y": 0, "width": 1, "height": 1, "url": "http://" + strings.Repeat("'", 499_000)}}),
		"a label that grows":        board(t, []fields{group("g", fields{"label": strings.Repeat("&", 490_000)})}),
		"a board of a million":      board(t, []fields{with(text("a", -1_000_000, -1_000_000, ""), fields{"width": 1_000_000, "height": 1_000_000})}, edge("e", "a", "a")),
		"a number of many digits":   board(t, []fields{with(text("a", 0, 0, ""), fields{"x": raw("1." + strings.Repeat("7", 490_000))})}),
		"a great many other fields": `{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":9,"height":9,"text":"","more":[` + strings.Repeat("{},", 160_000) + "1]}]}",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := inTime(t, file); err != nil {
				t.Errorf("Show = %v, want a page", err)
			}
		})
	}
}

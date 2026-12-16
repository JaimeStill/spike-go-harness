package canvas

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/documents/internal/markdown"
)

const pageHead = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>`

const pageStyle = `</title>
<style>` + markdown.Style + `main { position: relative; overflow: clip; font-size: .875rem; }
svg { position: absolute; inset: 0; color: #59636e; pointer-events: none; }
path { fill: none; stroke: currentColor; stroke-width: 2; }
.tip { fill: currentColor; stroke: none; }
.node { position: absolute; contain: strict; content-visibility: auto; overflow: auto; scrollbar-width: thin; padding: .75rem; border: 1px solid #818b98; border-radius: .5rem; background: #fff; }
.node > :first-child { margin-block-start: 0; }
.node > :last-child { margin-block-end: 0; }
p, ul, ol, blockquote, pre, .table { margin-block-end: .5em; }
.node a { color: #0550ae; }
.node h1 { font-size: 1.5em; }
.node h2 { font-size: 1.25em; }
.node h3 { font-size: 1.125em; }
.node .kind { margin: 0; color: #59636e; font-size: .75rem; line-height: 1.25; }
.group { overflow: clip; padding: 0; background: rgb(129 139 152 / .1); pointer-events: none; }
.group p { inline-size: fit-content; max-inline-size: 100%; padding: .0625rem .5rem; overflow: auto hidden; scrollbar-width: none; background: rgb(255 255 255 / .8); font-size: .75rem; font-weight: 600; line-height: 1.125rem; text-overflow: ellipsis; white-space: nowrap; pointer-events: auto; }
ul.edges { margin: 0; padding: 0; list-style: none; }
.edges span { position: absolute; inset: 0 auto auto 0; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.edges b { position: absolute; translate: -50% -50%; inline-size: max-content; max-inline-size: 15rem; max-block-size: 7.5rem; overflow: auto; scrollbar-width: thin; padding: .125rem .5rem; border: 1px solid #59636e; border-radius: .25rem; background: #fff; font-size: .8125rem; font-weight: 400; line-height: 1.125rem; text-align: center; }
.start { position: absolute; margin: 0; inset: .5rem auto auto .5rem; }
#start { scroll-margin: 2.5rem; }
</style>
</head>
<body>
`

const (
	mostPage    = 5_000_000
	margin      = 40
	openWidth   = 320
	openHeight  = 300
	mostName    = 60
	padding     = 12
	labelWide   = 240
	labelNarrow = 72
	labelTall   = 120
	labelLine   = 18
	letterWide  = 8
	otherWide   = 14
)

type drawing struct {
	page    []byte
	missing []string
}

func draw(b board) (drawing, error) {
	var d drawing
	texts := markdown.NewPage()
	bodies, names := make([]string, len(b.nodes)), make([]string, len(b.nodes))
	title := ""
	for i, n := range b.nodes {
		names[i] = n.content
		switch n.kind {
		case "text":
			text, err := texts.Draw([]byte(n.content))
			if err != nil {
				return drawing{}, fmt.Errorf("node %s can't be drawn: %w", markdown.Quote(n.id), err)
			}
			bodies[i], names[i] = strings.Join(text.Parts, ""), html.UnescapeString(text.Lead)
			title = cmp.Or(title, text.Title)
			d.missing = append(d.missing, text.Missing...)
		case "file":
			bodies[i] = "<p class=\"kind\">File</p>\n<p>" + html.EscapeString(n.content) + "</p>\n"
		case "link":
			bodies[i] = "<p class=\"kind\">Link</p>\n<p>" + markdown.Link(n.content) + "</p>\n"
		case "group":
			if name := html.EscapeString(strings.TrimSpace(n.content)); name != "" {
				bodies[i] = `<p title="` + name + `">` + name + "</p>\n"
			}
		}
		names[i] = html.EscapeString(short(cmp.Or(strings.TrimSpace(names[i]), n.id)))
	}
	lines, area := layOut(b)
	var page bytes.Buffer
	page.WriteString(pageHead + cmp.Or(title, "Whiteboard") + pageStyle)
	width, height := area.high.x-area.low.x, area.high.y-area.low.y
	fmt.Fprintf(&page, "<main aria-label=\"Whiteboard\" style=\"width:%[1]spx;height:%[2]spx\">\n", number(width), number(height))
	start := startNode(b.nodes, area.low)
	if start >= 0 {
		page.WriteString("<p class=\"start\"><a href=\"#start\">Go to the nearest node</a></p>\n")
	}
	if len(lines) > 0 {
		fmt.Fprintf(&page, "<svg aria-hidden=\"true\" width=\"%s\" height=\"%s\" viewBox=\"%s %[1]s %[2]s\">\n", number(width), number(height), area.low)
		for i, e := range b.edges {
			writeLine(&page, e, lines[i])
		}
		page.WriteString("</svg>\n")
	}
	for i, n := range b.nodes {
		writeNode(&page, n, area.low, i == start)
		page.WriteString(bodies[i] + "</div>\n")
	}
	if len(lines) > 0 {
		page.WriteString("<ul class=\"edges\" aria-label=\"Edges\">\n")
		for i, e := range b.edges {
			writeLabel(&page, e, lines[i], area.low, names)
		}
		page.WriteString("</ul>\n")
	}
	page.WriteString("</main>\n</body>\n</html>\n")
	if page.Len() > mostPage {
		return drawing{}, errors.New("the board draws as a page of over 5 MB; make its texts, paths, and labels shorter, or split it into two boards")
	}
	d.page = page.Bytes()
	return d, nil
}

func writeNode(page *bytes.Buffer, n node, low point, start bool) {
	class, id, style := "node", "", ""
	if n.kind == "group" {
		class = "node group"
	} else if room := min(n.width, n.height) / 8; room < padding {
		style = fmt.Sprintf(";padding:%dpx", room)
	}
	if start {
		id = ` id="start"`
	}
	if n.color != nil {
		fill := n.color.fill()
		if n.kind == "group" {
			fill = n.color.veil()
		}
		style += ";border-color:" + n.color.line() + ";background:" + fill
	}
	fmt.Fprintf(page, "<div class=\"%s\"%s style=\"left:%spx;top:%spx;width:%dpx;height:%dpx%s\">\n",
		class, id, number(float64(n.x)-low.x), number(float64(n.y)-low.y), n.width, n.height, style)
}

func writeLine(page *bytes.Buffer, e edge, l line) {
	page.WriteString("<g")
	if e.color != nil {
		page.WriteString(` style="color:` + e.color.line() + `"`)
	}
	page.WriteString(`><path d="` + l.path + `"/>`)
	if e.fromArrow {
		page.WriteString(`<path class="tip" d="` + arrow(l.start, l.startSide) + `"/>`)
	}
	if e.toArrow {
		page.WriteString(`<path class="tip" d="` + arrow(l.end, l.endSide) + `"/>`)
	}
	page.WriteString("</g>\n")
}

func writeLabel(page *bytes.Buffer, e edge, l line, low point, names []string) {
	page.WriteString("<li><span>" + sentence(e, names) + "</span>")
	if e.label != "" {
		style := fmt.Sprintf("left:%spx;top:%spx", number(l.middle.x-low.x), number(l.middle.y-low.y))
		if l.widest < labelWide {
			style += ";max-width:" + number(l.widest) + "px"
		}
		if e.color != nil {
			style += ";border-color:" + e.color.line()
		}
		page.WriteString(` <b style="` + style + `">` + html.EscapeString(e.label) + "</b>")
	}
	page.WriteString("</li>\n")
}

func sentence(e edge, names []string) string {
	from, to := "“"+names[e.from]+"”", "“"+names[e.to]+"”"
	said := "Between " + from + " and " + to
	switch {
	case e.fromArrow && e.toArrow:
		said += ", both ways"
	case e.toArrow:
		said = "From " + from + " to " + to
	case e.fromArrow:
		said = "From " + to + " to " + from
	}
	if e.label != "" {
		return said + ":"
	}
	return said
}

func short(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= mostName {
		return text
	}
	return string([]rune(text)[:mostName]) + "…"
}

func startNode(nodes []node, low point) int {
	nearest, least := 0, math.Inf(1)
	for i, n := range nodes {
		x, y := float64(n.x)-low.x, float64(n.y)-low.y
		if x < openWidth && y < openHeight {
			return -1
		}
		if away := math.Hypot(x, y); away < least {
			nearest, least = i, away
		}
	}
	return nearest
}

func number(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

package canvas

import (
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/documents/internal/look"
	"github.com/JaimeStill/spike-go-harness/documents/internal/markdown"
)

//go:embed board.html.tmpl
var markup string

var page = look.New("board", markup)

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

type boardView struct {
	Title         string
	Width, Height string
	Corner        string
	Far           bool
	Nodes         []nodeView
	Edges         []edgeView
}

type nodeView struct {
	Kind             string
	Nearest          bool
	Left, Top        string
	Width, Height    int
	Padding          *int
	Line, Fill, Veil string
	Text, Link       template.HTML
	Name             string
}

type edgeView struct {
	Color string
	Path  string
	Tips  []string
	Said  string
	Label *labelView
}

type labelView struct {
	Left, Top, Widest string
	Line              string
	Text              string
}

func draw(b board) (drawing, error) {
	var d drawing
	lines, area := layOut(b)
	nearest := startNode(b.nodes, area.low)
	view := boardView{
		Width:  number(area.high.x - area.low.x),
		Height: number(area.high.y - area.low.y),
		Corner: area.low.String(),
		Far:    nearest >= 0,
	}
	texts := markdown.NewPage()
	names := make([]string, len(b.nodes))
	for i, n := range b.nodes {
		v := viewNode(n, area.low)
		v.Nearest = i == nearest
		names[i] = n.content
		switch n.kind {
		case "text":
			text, err := texts.Draw([]byte(n.content))
			if err != nil {
				return drawing{}, fmt.Errorf("node %s can't be drawn: %w", markdown.Quote(n.id), err)
			}
			v.Text, names[i] = text.Parts[0], text.Lead
			view.Title = cmp.Or(view.Title, text.Title)
			d.missing = append(d.missing, text.Missing...)
		case "file":
			v.Name = n.content
		case "link":
			v.Link = markdown.Link(n.content)
		case "group":
			v.Name = strings.TrimSpace(n.content)
		}
		names[i] = short(cmp.Or(strings.TrimSpace(names[i]), n.id))
		view.Nodes = append(view.Nodes, v)
	}
	for i, e := range b.edges {
		view.Edges = append(view.Edges, viewEdge(e, lines[i], area.low, names))
	}
	var drawn bytes.Buffer
	if err := page.Execute(&drawn, view); err != nil {
		return drawing{}, fmt.Errorf("the board can't be drawn: %w", err)
	}
	if drawn.Len() > mostPage {
		return drawing{}, errors.New("the board draws as a page of over 5 MB; make its texts, paths, and labels shorter, or split it into two boards")
	}
	d.page = drawn.Bytes()
	return d, nil
}

func viewNode(n node, low point) nodeView {
	v := nodeView{
		Kind: n.kind,
		Left: number(float64(n.x) - low.x), Top: number(float64(n.y) - low.y),
		Width: n.width, Height: n.height,
	}
	group := n.kind == "group"
	if room := min(n.width, n.height) / 8; !group && room < padding {
		v.Padding = &room
	}
	if n.color != nil {
		v.Line = n.color.line()
		if group {
			v.Veil = n.color.channels()
		} else {
			v.Fill = n.color.fill()
		}
	}
	return v
}

func viewEdge(e edge, l line, low point, names []string) edgeView {
	v := edgeView{Path: l.path, Said: sentence(e, names)}
	if e.color != nil {
		v.Color = e.color.line()
	}
	if e.fromArrow {
		v.Tips = append(v.Tips, arrow(l.start, l.startSide))
	}
	if e.toArrow {
		v.Tips = append(v.Tips, arrow(l.end, l.endSide))
	}
	if e.label != "" {
		v.Label = &labelView{
			Left: number(l.middle.x - low.x), Top: number(l.middle.y - low.y),
			Line: v.Color, Text: e.label,
		}
		if l.widest < labelWide {
			v.Label.Widest = number(l.widest)
		}
	}
	return v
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

package canvas

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/documents/internal/markdown"
)

const (
	mostBytes = 500_000
	mostParts = 2000
	farthest  = 1_000_000
)

var lineFeeds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

type board struct {
	nodes       []node
	edges       []edge
	backgrounds []string
	colors      []string
}

type node struct {
	id, kind            string
	x, y, width, height int
	color               *color
	content             string
}

type edge struct {
	from, to           int
	fromSide, toSide   side
	fromArrow, toArrow bool
	color              *color
	label              string
}

func read(data []byte) (board, error) {
	if len(data) > mostBytes {
		return board{}, fmt.Errorf("the board is %d bytes, more than the %d (500 kB) a board may be; "+
			"use smaller images, or split it into two boards", len(data), mostBytes)
	}
	if !utf8.Valid(data) {
		return board{}, errors.New("the board isn't valid UTF-8 text; write it as UTF-8")
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var whole jsontext.Value
	if err := json.Unmarshal(data, &whole); err != nil {
		return board{}, invalid(data, err)
	}
	if whole.Kind() != jsontext.KindBeginObject {
		return board{}, errors.New(`the board isn't a JSON object; write it as {"nodes": [...], "edges": [...]}`)
	}
	top := newMembers(whole, "the board")
	nodes, edges := top.list("nodes"), top.list("edges")
	if top.err != nil {
		return board{}, top.err
	}
	if len(nodes) == 0 {
		return board{}, errors.New("the board has no nodes; write at least one node")
	}
	if parts := len(nodes) + len(edges); parts > mostParts {
		return board{}, fmt.Errorf("the board has %d nodes and edges, more than the %d a board may have; split it into two boards", parts, mostParts)
	}
	return readParts(nodes, edges)
}

func invalid(data []byte, err error) error {
	syntax, ok := errors.AsType[*jsontext.SyntacticError](err)
	if !ok {
		return fmt.Errorf("the board can't be read as JSON: %w", err)
	}
	before := data[:min(int(syntax.ByteOffset), len(data))]
	line := bytes.Count(before, []byte("\n")) + 1
	column := utf8.RuneCount(before[bytes.LastIndexByte(before, '\n')+1:]) + 1
	if errors.Is(err, jsontext.ErrDuplicateName) {
		return fmt.Errorf("an object has the field %s twice, the second at line %d, column %d; keep one",
			markdown.Quote(syntax.JSONPointer.LastToken()), line, column)
	}
	cause := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return utf8.RuneError
	}, syntax.Err.Error())
	return fmt.Errorf("the board isn't valid JSON: %s, at line %d, column %d; fix it there", cause, line, column)
}

func readParts(nodes, edges []jsontext.Value) (board, error) {
	var b board
	places := map[string]int{}
	for i, value := range nodes {
		m := newPart(value, "node", i)
		n := m.node()
		if m.err != nil {
			return board{}, m.err
		}
		if _, found := places[n.id]; found {
			return board{}, fmt.Errorf("two nodes have the id %s; give each its own, and point the edges at the right one", markdown.Quote(n.id))
		}
		places[n.id] = i
		b.nodes = append(b.nodes, n)
		b.note(m)
	}
	ids := map[string]bool{}
	for i, value := range edges {
		m := newPart(value, "edge", i)
		e := m.edge(places)
		if m.err != nil {
			return board{}, m.err
		}
		if ids[m.id] {
			return board{}, fmt.Errorf("two edges have the id %s; give each its own", markdown.Quote(m.id))
		}
		ids[m.id] = true
		b.edges = append(b.edges, e)
		b.note(m)
	}
	return b, nil
}

func (b *board) note(m *members) {
	if m.background != "" && !slices.Contains(b.backgrounds, m.background) {
		b.backgrounds = append(b.backgrounds, m.background)
	}
	if m.unknownColor != nil && !slices.Contains(b.colors, *m.unknownColor) {
		b.colors = append(b.colors, *m.unknownColor)
	}
}

type members struct {
	who          string
	id           string
	fields       map[string]jsontext.Value
	background   string
	unknownColor *string
	err          error
}

func newMembers(value jsontext.Value, who string) *members {
	m := &members{who: who}
	if value.Kind() != jsontext.KindBeginObject {
		m.refuse(`isn't an object; write it as {"id": ..., and its other fields}`)
	} else if err := json.Unmarshal(value, &m.fields); err != nil {
		m.refuse("can't be read: %w", err)
	}
	return m
}

func newPart(value jsontext.Value, what string, place int) *members {
	m := newMembers(value, fmt.Sprintf("%s number %d", what, place+1))
	m.id = m.text("id")
	if m.err == nil {
		m.who = what + " " + markdown.Quote(m.id)
	}
	return m
}

func (m *members) refuse(format string, args ...any) {
	if m.err == nil {
		m.err = fmt.Errorf("%s "+format, append([]any{m.who}, args...)...)
	}
}

func (m *members) list(name string) []jsontext.Value {
	value, found := m.fields[name]
	if !found {
		return nil
	}
	if value.Kind() != jsontext.KindBeginArray {
		m.refuse("has %s that aren't an array; write them as [...]", name)
		return nil
	}
	var list []jsontext.Value
	if err := json.Unmarshal(value, &list); err != nil {
		m.refuse("has %s that can't be read: %w", name, err)
	}
	return list
}

func (m *members) text(name string) string {
	if _, found := m.fields[name]; !found {
		m.refuse("has no %s; give it one, as a string", name)
	}
	text, _ := m.optional(name)
	return text
}

func (m *members) optional(name string) (text string, found bool) {
	value, found := m.fields[name]
	if !found {
		return "", false
	}
	if value.Kind() != jsontext.KindString {
		m.refuse("has %s that isn't a string; write it in quotation marks", article(name))
		return "", false
	}
	if err := json.Unmarshal(value, &text); err != nil {
		m.refuse("has %s that can't be read: %w", article(name), err)
	}
	return text, true
}

func (m *members) choice(name string, choices ...string) string {
	text, found := m.optional(name)
	if found && !slices.Contains(choices, text) {
		last := len(choices) - 1
		m.refuse("has the %s %s; use %s, or %s", name, markdown.Quote(text), strings.Join(choices[:last], ", "), choices[last])
	}
	return text
}

func (m *members) end(name string) string {
	text, found := m.optional(name)
	if found && text != "none" && text != "arrow" {
		m.refuse("has the %s %s; use none or arrow", name, markdown.Quote(text))
	}
	return text
}

func (m *members) pixels(name string) float64 {
	value, found := m.fields[name]
	if !found {
		m.refuse("has no %s; give it one, as a whole number of pixels", name)
		return 0
	}
	if value.Kind() != jsontext.KindNumber {
		m.refuse("has %s that isn't a number; write it as a whole number of pixels, without quotation marks", article(name))
		return 0
	}
	v, _ := strconv.ParseFloat(string(value), 64)
	return v
}

func (m *members) position(name string) int {
	v := m.pixels(name)
	if v < -farthest || v > farthest {
		m.refuse("has %s past a million pixels from 0; move the board nearer to 0", article(name))
		return 0
	}
	return int(math.Round(v))
}

func (m *members) size(name string) int {
	v := m.pixels(name)
	switch {
	case v < 1:
		m.refuse("has %s under 1 pixel; make it larger", article(name))
		return 0
	case v > farthest:
		m.refuse("has %s past a million pixels; make it smaller", article(name))
		return 0
	}
	return int(math.Round(v))
}

func (m *members) color() *color {
	text, found := m.optional("color")
	if !found {
		return nil
	}
	c, known := newColor(text)
	if !known {
		m.unknownColor = &text
		return nil
	}
	return &c
}

func (m *members) node() node {
	n := node{id: m.id, kind: m.text("type")}
	if m.err == nil {
		m.choice("type", "text", "file", "link", "group")
	}
	n.x, n.y = m.position("x"), m.position("y")
	n.width, n.height = m.size("width"), m.size("height")
	n.color = m.color()
	switch n.kind {
	case "text":
		n.content = lineFeeds.Replace(m.text("text"))
	case "file":
		n.content = m.text("file")
		subpath, found := m.optional("subpath")
		if found && !strings.HasPrefix(subpath, "#") {
			m.refuse("has the subpath %s; start it with #, or leave it out", markdown.Quote(subpath))
		}
		n.content += subpath
	case "link":
		n.content = m.text("url")
	case "group":
		n.content, _ = m.optional("label")
		m.background, _ = m.optional("background")
		m.choice("backgroundStyle", "cover", "ratio", "repeat")
	}
	return n
}

func (m *members) edge(places map[string]int) edge {
	return edge{
		from:      m.joined(places, "fromNode"),
		to:        m.joined(places, "toNode"),
		fromSide:  m.side("fromSide"),
		toSide:    m.side("toSide"),
		fromArrow: m.end("fromEnd") == "arrow",
		toArrow:   m.end("toEnd") != "none",
		color:     m.color(),
		label:     m.label(),
	}
}

func (m *members) joined(places map[string]int, name string) int {
	id := m.text(name)
	place, found := places[id]
	if !found {
		m.refuse("has the %s %s, which is no node's id; point it at a node, or leave the edge out", name, markdown.Quote(id))
	}
	return place
}

func (m *members) side(name string) side {
	return side(slices.Index(sides, m.choice(name, sides...)))
}

func (m *members) label() string {
	text, _ := m.optional("label")
	return strings.TrimSpace(text)
}

func article(name string) string {
	if name == "id" || name == "x" {
		return "an " + name
	}
	return "a " + name
}

package canvas_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/canvas"
	"github.com/JaimeStill/spike-go-harness/documents/palette"
)

const pixel = "data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA="

var (
	nodeHTML  = regexp.MustCompile(`(?s)<div class="(node[^"]*)"( id="start")? style="left:([-\d.]+)px;top:([-\d.]+)px;width:(\d+)px;height:(\d+)px([^"]*)">\n(.*?)</div>\n(?:<div class="node|<ul class="edges|</main>)`)
	lineHTML  = regexp.MustCompile(`<g(?: class="([^"]*)")?(?: style="([^"]*)")?><path d="([^"]*)"/>((?:<path class="tip" d="[^"]*"/>)*)</g>`)
	labelHTML = regexp.MustCompile(`<li><span>([^<]*)</span>(?: <b(?: class="([^"]*)")? style="left:([-\d.]+)px;top:([-\d.]+)px([^"]*)">([^<]*)</b>)?</li>`)
	boardHTML = regexp.MustCompile(`<main aria-label="Whiteboard" style="width:(\d+)px;height:(\d+)px">`)
	digits    = regexp.MustCompile(`-?\d+(?:\.\d+)?`)
)

func boardType(t *testing.T) artifact.Type {
	t.Helper()
	kind, err := canvas.Type(palette.Colors{})
	if err != nil {
		t.Fatal(err)
	}
	return kind
}

type fields map[string]any

func with(base fields, more ...fields) fields {
	all := fields{}
	for _, f := range append([]fields{base}, more...) {
		for name, value := range f {
			if all[name] = value; value == nil {
				delete(all, name)
			}
		}
	}
	return all
}

func text(id string, x, y int, words string) fields {
	return fields{"id": id, "type": "text", "x": x, "y": y, "width": 200, "height": 100, "text": words}
}

func group(id string, more fields) fields {
	return with(fields{"id": id, "type": "group", "x": 0, "y": 0, "width": 300, "height": 200}, more)
}

func edge(id, from, to string, more ...fields) fields {
	return with(fields{"id": id, "fromNode": from, "toNode": to}, more...)
}

func raw(text string) jsontext.Value { return jsontext.Value(text) }

func board(t *testing.T, nodes []fields, edges ...fields) string {
	t.Helper()
	data, err := json.Marshal(map[string][]fields{"nodes": nodes, "edges": edges}, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func show(t *testing.T, file string) string {
	t.Helper()
	page, err := boardType(t).Show([]byte(file))
	if err != nil {
		t.Fatalf("Show(%.200q) = %v", file, err)
	}
	return string(page)
}

func noted(t *testing.T, file string) string {
	t.Helper()
	note, err := boardType(t).Check([]byte(file))
	if err != nil {
		t.Fatalf("Check(%.200q) = %v", file, err)
	}
	return note
}

func refused(t *testing.T, file, says string) {
	t.Helper()
	c := boardType(t)
	note, err := c.Check([]byte(file))
	if err == nil || note != "" || !strings.Contains(err.Error(), says) {
		t.Errorf("Check(%.200q) = %q, %v, want an error saying %q", file, note, err, says)
		return
	}
	if strings.ContainsAny(err.Error(), "\n\r\x1b\u202e") || len(err.Error()) > 500 {
		t.Errorf("Check(%.200q) = %q, want one short line that is safe to read", file, err)
	}
	if page, shown := c.Show([]byte(file)); shown == nil || page != nil || shown.Error() != err.Error() {
		t.Errorf("Show(%.200q) = %d bytes, %v, want Check's error, %v", file, len(page), shown, err)
	}
}

type drawnNode struct {
	class, style, body  string
	start               bool
	x, y, width, height float64
}

func drawnNodes(page string) []drawnNode {
	var nodes []drawnNode
	for {
		at := nodeHTML.FindStringSubmatchIndex(page)
		if at == nil {
			return nodes
		}
		group := func(i int) string {
			if at[2*i] < 0 {
				return ""
			}
			return page[at[2*i]:at[2*i+1]]
		}
		nodes = append(nodes, drawnNode{
			class: group(1), start: group(2) != "", style: group(7), body: strings.TrimSpace(group(8)),
			x: number(group(3)), y: number(group(4)), width: number(group(5)), height: number(group(6)),
		})
		page = page[at[17]:]
	}
}

type drawnLine struct {
	class, style string
	path         []float64
	tips         int
}

func drawnLines(page string) []drawnLine {
	var lines []drawnLine
	for _, match := range lineHTML.FindAllStringSubmatch(page, -1) {
		line := drawnLine{class: match[1], style: match[2], tips: strings.Count(match[4], "<path")}
		for _, n := range digits.FindAllString(match[3], -1) {
			line.path = append(line.path, number(n))
		}
		lines = append(lines, line)
	}
	return lines
}

func number(s string) float64 {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		panic(fmt.Sprintf("%q: %v", s, err))
	}
	return n
}

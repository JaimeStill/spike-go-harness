package canvas_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/canvas"
)

func TestTheTypeRegisters(t *testing.T) {
	types, err := artifact.NewTypes([]artifact.Type{canvas.Type()})
	if err != nil {
		t.Fatal(err)
	}
	if got := types.MediaType("", "plan.canvas"); got != "application/vnd.jsoncanvas+json" {
		t.Errorf("a file named .canvas is saved as %q", got)
	}
}

func TestAFileThatIsNoBoardIsRefused(t *testing.T) {
	for file, says := range map[string]string{
		"":                                    "isn't valid JSON: unexpected EOF, at line 1, column 1",
		"{\n \"nodes\": [}":                   "isn't valid JSON: invalid character '}'",
		"{\n \"é\": x}":                       "at line 2, column 7",
		"{\"nodes\":[{\"x\":\"\\u\u202e\"}]}": "isn't valid JSON: ",
		"{} {}":                               "isn't valid JSON",
		"// a\n{}":                            "isn't valid JSON",
		"{\"nodes\": \"\xff\"}":               "isn't valid UTF-8",
		"[]":                                  `the board isn't a JSON object; write it as {"nodes": [...], "edges": [...]}`,
		"null":                                "the board isn't a JSON object",
		"{}":                                  "the board has no nodes; write at least one node",
		`{"nodes": [], "edges": []}`:          "the board has no nodes",
		`{"nodes": {}}`:                       "the board has nodes that aren't an array",
		`{"nodes": null}`:                     "the board has nodes that aren't an array",
		`{"nodes": [], "edges": "a"}`:         "the board has edges that aren't an array",
		`{"nodes": [1]}`:                      "node number 1 isn't an object",
		"{\"nodes\": [{\"id\": \"a\",\n\"id\": \"b\"}]}":   `an object has the field "id" twice, the second at line 2, column 1; keep one`,
		`{"nodes": [{"a": {"b\u202e": 1, "b\u202e": 2}}]}`: `the field "b\u202e" twice`,
	} {
		refused(t, file, says)
	}
}

func TestAWrongFieldIsRefusedByTheNodesID(t *testing.T) {
	long := strings.Repeat("é", 100)
	for name, c := range map[string]struct {
		change fields
		says   string
	}{
		"no id":               {fields{"id": nil}, "node number 1 has no id; give it one, as a string"},
		"an id of a number":   {fields{"id": 7}, "node number 1 has an id that isn't a string"},
		"a long id":           {fields{"id": long, "x": nil}, `node "` + strings.Repeat("é", 60) + `…" has no x`},
		"an unsafe id":        {fields{"id": "b\n\u202e\x1b", "x": nil}, `node "b\n\u202e\x1b" has no x`},
		"no type":             {fields{"type": nil}, `node "a" has no type`},
		"an unknown type":     {fields{"type": "image"}, `node "a" has the type "image"; use text, file, link, or group`},
		"no x":                {fields{"x": nil}, `node "a" has no x; give it one, as a whole number of pixels`},
		"y in quotes":         {fields{"y": "7"}, `node "a" has a y that isn't a number`},
		"no width":            {fields{"width": nil}, `node "a" has no width`},
		"no height":           {fields{"height": nil}, `node "a" has no height`},
		"x too far":           {fields{"x": 1_000_001}, `node "a" has an x past a million pixels from 0`},
		"y too far":           {fields{"y": -1_000_000.4}, `node "a" has a y past a million pixels from 0`},
		"y beyond a number":   {fields{"y": raw("-1e999")}, `node "a" has a y past a million pixels from 0`},
		"no room":             {fields{"width": 0}, `node "a" has a width under 1 pixel`},
		"less than none":      {fields{"height": -5}, `node "a" has a height under 1 pixel`},
		"too wide":            {fields{"width": 1_000_001}, `node "a" has a width past a million pixels`},
		"a color of a number": {fields{"color": 1}, `node "a" has a color that isn't a string`},
		"no text":             {fields{"text": nil}, `node "a" has no text`},
		"a null text":         {fields{"text": raw("null")}, `node "a" has a text that isn't a string`},
		"no file":             {fields{"type": "file"}, `node "a" has no file`},
		"a subpath":           {fields{"type": "file", "file": "b", "subpath": "c"}, `node "a" has the subpath "c"; start it with #`},
		"no url":              {fields{"type": "link"}, `node "a" has no url`},
		"a label":             {fields{"type": "group", "label": 1}, `node "a" has a label that isn't a string`},
		"a background":        {fields{"type": "group", "background": true}, `node "a" has a background that isn't a string`},
		"a background style":  {fields{"type": "group", "backgroundStyle": "b"}, `node "a" has the backgroundStyle "b"; use cover, ratio, or repeat`},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, board(t, []fields{with(text("a", 0, 0, "b"), c.change)}), c.says)
		})
	}
}

func TestAWrongEdgeIsRefusedByItsID(t *testing.T) {
	for name, c := range map[string]struct {
		change fields
		says   string
	}{
		"no id":            {fields{"id": nil}, "edge number 1 has no id"},
		"no start":         {fields{"fromNode": nil}, `edge "e" has no fromNode`},
		"no end":           {fields{"toNode": nil}, `edge "e" has no toNode`},
		"a missing node":   {fields{"toNode": "c"}, `edge "e" has the toNode "c", which is no node's id`},
		"a missing start":  {fields{"fromNode": "c"}, `edge "e" has the fromNode "c", which is no node's id`},
		"an unknown side":  {fields{"fromSide": "middle"}, `edge "e" has the fromSide "middle"; use top, right, bottom, or left`},
		"the other side":   {fields{"toSide": ""}, `edge "e" has the toSide ""; use top`},
		"an unknown end":   {fields{"toEnd": "dot"}, `edge "e" has the toEnd "dot"; use none or arrow`},
		"the other end":    {fields{"fromEnd": false}, `edge "e" has a fromEnd that isn't a string`},
		"a label in parts": {fields{"label": []string{"a"}}, `edge "e" has a label that isn't a string`},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, board(t, []fields{text("a", 0, 0, ""), text("b", 400, 0, "")}, edge("e", "a", "b", c.change)), c.says)
		})
	}
}

func TestIDsDontRepeat(t *testing.T) {
	a, b := text("a", 0, 0, ""), text("b", 400, 0, "")
	refused(t, board(t, []fields{a, b, a}), `two nodes have the id "a"`)
	refused(t, board(t, []fields{a, b}, edge("e", "a", "b"), edge("e", "b", "a")), `two edges have the id "e"`)
	noted(t, board(t, []fields{a, b}, edge("a", "a", "b")))
}

func TestABoardMayBeAsLargeAsItsLimits(t *testing.T) {
	filled := func(size int) string {
		empty := len(board(t, []fields{text("a", 0, 0, "")}))
		return board(t, []fields{text("a", 0, 0, strings.Repeat("b", size-empty))})
	}
	noted(t, filled(500_000))
	refused(t, filled(500_001), "the board is 500001 bytes, more than the 500000 (500 kB)")

	var nodes, edges []fields
	for i := range 1000 {
		nodes = append(nodes, text(fmt.Sprint(i), i, i, ""))
		edges = append(edges, edge(fmt.Sprint(i), fmt.Sprint(i), "0"))
	}
	noted(t, board(t, nodes, edges...))
	refused(t, board(t, append(nodes, text("b", 0, 0, "")), edges...), "the board has 2001 nodes and edges, more than the 2000")

	far := fields{"x": -1_000_000, "y": 1_000_000, "width": 1_000_000, "height": 1}
	noted(t, board(t, []fields{with(text("a", 0, 0, ""), far)}))
}

func TestWhatRealToolsWriteIsTaken(t *testing.T) {
	file := "\xef\xbb\xbf" + board(t, []fields{with(text("a", 0, 0, "b\r\n\r\nc"), fields{"x": 10.5, "y": -0.4, "width": 99.6, "styleAttributes": fields{"border": nil}})})
	file = strings.Replace(file, `"nodes"`, `"metadata": {"version": "1.0-1.0"}, "nodes"`, 1)
	if note := noted(t, file); note != "" {
		t.Errorf("Check = %q, want no note", note)
	}
	nodes := drawnNodes(show(t, file))
	if len(nodes) != 1 || nodes[0].width != 100 || nodes[0].body != "<p>b</p>\n<p>c</p>" {
		t.Errorf("the board is drawn as %+v", nodes)
	}
}

func TestTheNoteNamesWhatWontShow(t *testing.T) {
	nodes := []fields{
		group("g", fields{"background": "b.png", "backgroundStyle": "cover", "color": "red"}),
		group("h", fields{"background": "b.png"}),
		with(text("a", 0, 0, "![c](d.png) ![e]("+pixel+")"), fields{"color": "1"}),
		with(text("b", 0, 300, "![c](d.png) ![f](g.png)"), fields{"color": "#A0b1C2"}),
	}
	want := `Expect these images not to show when the file is opened: "d.png", "g.png". ` +
		`Put each image inside the file, as a data: URL of an image type, and save it again. ` +
		`Expect this background image not to show when the file is opened: "b.png". ` +
		`To show a picture, put it in a text node, as a data: URL of an image type, and save it again. ` +
		`Expect these colors not to show when the file is opened: "red", "#fff\n". ` +
		`Use "1" to "6", or a color such as "#1a7f37", and save it again.`
	if got := noted(t, board(t, nodes, edge("e", "a", "b", fields{"color": "#fff\n"}))); got != want {
		t.Errorf("Check = %q, want %q", got, want)
	}
	if got := noted(t, board(t, nodes[2:3])); !strings.HasPrefix(got, `Expect this image not to show when the file is opened: "d.png". `) {
		t.Errorf("Check = %q", got)
	}
	if got := noted(t, board(t, []fields{group("g", fields{"background": ""}), with(text("a", 0, 0, ""), fields{"color": ""})})); !strings.Contains(got, `this color not to show when the file is opened: "". `) {
		t.Errorf("Check = %q", got)
	}
}

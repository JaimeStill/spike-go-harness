package canvas_test

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestNodesAreDrawnInOrderAtTheirOwnPlaceAndSize(t *testing.T) {
	page := show(t, board(t, []fields{
		group("g", fields{"x": -1000, "y": -500, "width": 900, "height": 400, "label": " Plans & <b> "}),
		group("h", nil),
		with(text("a", -900, -400, "# One\n\n*two*\n\n---\n\nthree"), fields{"width": 250, "height": 60}),
		{"id": "f", "type": "file", "x": 0, "y": 0, "width": 200, "height": 80, "file": "a/<b>.md", "subpath": "#c"},
		{"id": "l", "type": "link", "x": 300, "y": 0, "width": 200, "height": 80, "url": "https://a.b/?c&d"},
		text("z", -900, -400, "over"),
	}))
	want := []drawnNode{
		{class: "node group", x: 40, y: 40, width: 900, height: 400, body: `<p title="Plans &amp; &lt;b&gt;">Plans &amp; &lt;b&gt;</p>`},
		{class: "node group", x: 1040, y: 540, width: 300, height: 200},
		{class: "node", x: 140, y: 140, width: 250, height: 60, style: ";padding:7px", body: "<h1>One</h1>\n<p><em>two</em></p>\n<hr>\n<p>three</p>"},
		{class: "node", x: 1040, y: 540, width: 200, height: 80, style: ";padding:10px", body: "<p class=\"kind\">File</p>\n<p>a/&lt;b&gt;.md#c</p>"},
		{class: "node", x: 1340, y: 540, width: 200, height: 80, style: ";padding:10px", body: "<p class=\"kind\">Link</p>\n<p><a rel=\"noreferrer\" href=\"https://a.b/?c&amp;d\">https://a.b/?c&amp;d</a></p>"},
		{class: "node", x: 140, y: 140, width: 200, height: 100, body: "<p>over</p>"},
	}
	if got := drawnNodes(page); !slices.Equal(got, want) {
		t.Errorf("the nodes are drawn as\n%+v, want\n%+v", got, want)
	}
	if !strings.Contains(page, "<title>One</title>") {
		t.Error("the page's title isn't the first heading")
	}
	if !strings.Contains(show(t, board(t, []fields{text("a", 0, 0, "b")})), "<title>Whiteboard</title>") {
		t.Error("a board with no heading has no title of its own")
	}
}

func TestThePageIsAsLargeAsWhatIsDrawn(t *testing.T) {
	a, b := text("a", -300, -200, ""), text("b", 100, 300, "")
	for name, c := range map[string]struct {
		edges         []fields
		width, height float64
	}{
		"nodes":                {nil, 680, 680},
		"a straight edge":      {[]fields{edge("e", "a", "b", fields{"fromSide": "right", "toSide": "left"})}, 680, 680},
		"a curve to the left":  {[]fields{edge("e", "a", "a", fields{"fromSide": "left", "toSide": "left", "toEnd": "none"})}, 740, 680},
		"a loop up and right":  {[]fields{edge("e", "b", "b")}, 720, 680},
		"a label on the curve": {[]fields{edge("e", "a", "a", fields{"fromSide": "left", "toSide": "left", "toEnd": "none", "label": strings.Repeat("b", 25)})}, 849, 680},
	} {
		t.Run(name, func(t *testing.T) {
			match := boardHTML.FindStringSubmatch(show(t, board(t, []fields{a, b}, c.edges...)))
			if match == nil {
				t.Fatal("the page has no board")
			}
			if w, h := number(match[1]), number(match[2]); w != c.width || h != c.height {
				t.Errorf("the board is %v by %v, want %v by %v", w, h, c.width, c.height)
			}
		})
	}
}

func TestAnEdgeJoinsTheSidesItNamesOrTheNearest(t *testing.T) {
	for name, c := range map[string]struct {
		x, y       int
		more       fields
		start, end [2]float64
	}{
		"to the right":       {400, 0, nil, [2]float64{200, 50}, [2]float64{400, 50}},
		"to the left":        {-400, 0, nil, [2]float64{0, 50}, [2]float64{-200, 50}},
		"down":               {0, 300, nil, [2]float64{100, 100}, [2]float64{100, 300}},
		"up":                 {0, -300, nil, [2]float64{100, 0}, [2]float64{100, -200}},
		"both named":         {400, 0, fields{"fromSide": "top", "toSide": "bottom"}, [2]float64{100, 0}, [2]float64{500, 100}},
		"the start is named": {400, 0, fields{"fromSide": "left"}, [2]float64{0, 50}, [2]float64{400, 50}},
		"the end is named":   {400, 0, fields{"toSide": "right"}, [2]float64{200, 50}, [2]float64{600, 50}},
		"nodes that touch":   {200, 0, nil, [2]float64{100, 0}, [2]float64{300, 0}},
	} {
		t.Run(name, func(t *testing.T) {
			lines := drawnLines(show(t, board(t, []fields{text("a", 0, 0, ""), text("b", c.x, c.y, "")}, edge("e", "a", "b", fields{"toEnd": "none"}, c.more))))
			if len(lines) != 1 || len(lines[0].path) != 8 || lines[0].tips != 0 {
				t.Fatalf("the edge is drawn as %+v", lines)
			}
			p := lines[0].path
			if start, end := [2]float64{p[0], p[1]}, [2]float64{p[6], p[7]}; start != c.start || end != c.end {
				t.Errorf("the edge runs from %v to %v, want %v to %v", start, end, c.start, c.end)
			}
		})
	}
}

func TestAnEdgesArrowsAndItsSentence(t *testing.T) {
	nodes := []fields{text("a", 0, 0, "Say **A & B**\n\nmore"), text("b", 400, 0, " "), group("c", fields{"y": 400, "label": strings.Repeat("d", 100)}), text("d", 0, 800, "<https://a.b>\n\nmore")}
	for name, c := range map[string]struct {
		more fields
		tips int
		said string
	}{
		"as it is by default": {nil, 1, "From “Say A &amp; B” to “b”"},
		"the other way":       {fields{"fromEnd": "arrow", "toEnd": "none"}, 1, "From “b” to “Say A &amp; B”"},
		"both ways":           {fields{"fromEnd": "arrow"}, 2, "Between “Say A &amp; B” and “b”, both ways"},
		"neither":             {fields{"fromEnd": "none", "toEnd": "none"}, 0, "Between “Say A &amp; B” and “b”"},
		"with a label":        {fields{"label": " c <i> "}, 1, "From “Say A &amp; B” to “b”:|c &lt;i&gt;"},
		"to a bare link":      {fields{"toNode": "d"}, 1, "From “Say A &amp; B” to “https://a.b”"},
		"to a long name":      {fields{"toNode": "c"}, 1, "From “Say A &amp; B” to “" + strings.Repeat("d", 60) + "…”"},
	} {
		t.Run(name, func(t *testing.T) {
			page := show(t, board(t, nodes, edge("e", "a", "b", c.more)))
			if lines := drawnLines(page); len(lines) != 1 || lines[0].tips != c.tips {
				t.Errorf("the edge is drawn as %+v, want %d arrows", lines, c.tips)
			}
			match := labelHTML.FindStringSubmatch(page)
			if match == nil {
				t.Fatal("the edge isn't described")
			}
			if got := strings.TrimSuffix(match[1]+"|"+match[6], "|"); got != c.said {
				t.Errorf("the edge reads %q, want %q", got, c.said)
			}
		})
	}
	if !strings.Contains(show(t, board(t, nodes, edge("e", "a", "b"))), `<svg aria-hidden="true"`) {
		t.Error("the lines aren't hidden from a screen reader")
	}
}

func TestLabelsOfOneLineDontCoverEachOther(t *testing.T) {
	page := show(t, board(t, []fields{text("a", 0, 0, ""), text("b", 300, 0, "")},
		edge("1", "a", "b", fields{"label": "ask"}), edge("2", "b", "a", fields{"label": "answer"}), edge("3", "a", "b", fields{"label": "thank"})))
	labels := labelHTML.FindAllStringSubmatch(page, -1)
	if len(labels) != 3 {
		t.Fatalf("the page has %d labels, want 3", len(labels))
	}
	for i := 1; i < len(labels); i++ {
		if down := number(labels[i][4]) - number(labels[i-1][4]); down < 24 {
			t.Errorf("label %d is %v pixels under the one before it, want 24 or more", i+1, down)
		}
	}
	if style := labels[0][5]; style != ";max-width:76px" {
		t.Errorf("a label in a gap of 100 pixels has the style %q, want it narrower than the gap", style)
	}
}

func TestACycleAndASelfEdgeAreDrawn(t *testing.T) {
	nodes := []fields{text("a", 0, 0, ""), text("b", 400, 0, ""), text("c", 200, 300, "")}
	if lines := drawnLines(show(t, board(t, nodes, edge("1", "a", "b"), edge("2", "b", "c"), edge("3", "c", "a")))); len(lines) != 3 {
		t.Errorf("a cycle of three is drawn as %d lines", len(lines))
	}
	for _, from := range []any{nil, "top", "right", "bottom", "left"} {
		for _, to := range []any{nil, "top", "right", "bottom", "left"} {
			lines := drawnLines(show(t, board(t, nodes, edge("e", "a", "a", fields{"fromSide": from, "toSide": to}))))
			if len(lines) != 1 {
				t.Fatalf("from %v to %v: %d lines, want 1", from, to, len(lines))
			}
			outside, p := 0.0, lines[0].path
			for i := 0; i+1 < len(p); i += 2 {
				outside = max(outside, -p[i], p[i]-200, -p[i+1], p[i+1]-100)
			}
			if outside < 40 || math.IsNaN(outside) {
				t.Errorf("from %v to %v: the line reaches %v pixels out of its node, want 40 or more", from, to, outside)
			}
		}
	}
}

func TestAColorIsDrawnAsItsHueAndAnUnknownOneAsNone(t *testing.T) {
	for given, want := range map[string]struct{ class, style string }{
		"1":       {"hue red", ""},
		"2":       {"hue orange", ""},
		"3":       {"hue yellow", ""},
		"4":       {"hue green", ""},
		"5":       {"hue cyan", ""},
		"6":       {"hue purple", ""},
		"#000000": {"hue", "--hex:#000000"},
		"#A0b1C2": {"hue", "--hex:#A0b1C2"},
		"":        {}, "0": {}, "7": {}, "red": {}, "#0af": {}, "#12345g": {}, "#1234567": {}, "#123456\n": {}, " #123456": {},
		"red;background:url(//a.b)": {}, "#123456;color:red": {}, "\"><script>": {},
	} {
		page := show(t, board(t, []fields{with(text("a", 0, 0, ""), fields{"color": given}), group("g", fields{"x": 400, "color": given})},
			edge("e", "a", "g", fields{"color": given, "label": "c"})))
		class, style := strings.TrimSuffix(" "+want.class, " "), strings.TrimSuffix(";"+want.style, ";")
		nodes := drawnNodes(page)
		if got := nodes[0]; got.class != "node"+class || got.style != style {
			t.Errorf("a node of color %q is %q with the style %q, want %+v", given, got.class, got.style, want)
		}
		if got := nodes[1]; got.class != "node group"+class || got.style != style {
			t.Errorf("a group of color %q is %q with the style %q, want %+v", given, got.class, got.style, want)
		}
		if got := drawnLines(page)[0]; got.class != want.class || got.style != want.style {
			t.Errorf("an edge of color %q is %q with the style %q, want %+v", given, got.class, got.style, want)
		}
		if got := labelHTML.FindStringSubmatch(page); got[2] != want.class || got[5] != ";max-width:176px"+style {
			t.Errorf("the label of an edge of color %q is %q with the style %q, want %+v", given, got[2], got[5], want)
		}
	}
}

func TestASparseBoardIsSmallAndSaysWhereItsNodesAre(t *testing.T) {
	far := fields{"x": 1_000_000, "y": -1_000_000}
	file := board(t, []fields{text("a", -1_000_000, 1_000_000, "a"), with(text("b", 0, 0, "b"), far), text("c", 0, 0, "c")}, edge("e", "a", "b"))
	page := show(t, file)
	dense := board(t, []fields{text("a", 0, 0, "a"), text("b", 400, 0, "b"), text("c", 0, 300, "c")}, edge("e", "a", "b"))
	if most := len(show(t, dense)) + 250; len(page) > most {
		t.Errorf("the page is %d bytes, want at most %d, the size with its nodes close together and a little more", len(page), most)
	}
	if match := boardHTML.FindStringSubmatch(page); match == nil || match[1] != "2000280" || match[2] != "2000180" {
		t.Errorf("the board is %v, want 2000280 by 2000180", match)
	}
	if !strings.Contains(page, `<a href="#start">Go to the nearest node</a>`) {
		t.Error("a page that opens on nothing doesn't say where its nodes are")
	}
	var started []bool
	for _, n := range drawnNodes(page) {
		started = append(started, n.start)
	}
	if !slices.Equal(started, []bool{false, false, true}) {
		t.Errorf("the link goes to %v, want the third node", started)
	}
	if near := show(t, board(t, []fields{text("a", 5, 5, "a"), text("b", 900_000, 0, "b")})); strings.Contains(near, `"#start"`) {
		t.Error("a page that opens on a node has a link to the nearest")
	}
}

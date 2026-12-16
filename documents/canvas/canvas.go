package canvas

import (
	"fmt"
	"strings"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/internal/markdown"
)

// Type returns the type of a whiteboard, application/vnd.jsoncanvas+json.
//
// # The board
//
// A board is one JSON object of JSON Canvas 1.0, whose nodes are text in Markdown, files, links, and groups, and
// whose edges join them. Fields that the format doesn't name are ignored. A position or a size with a fraction is
// rounded to the nearest pixel. Edges may form a cycle, and an edge may join a node to itself.
//
// # The check
//
// Check refuses a board of over 500 kB, or that isn't UTF-8 or JSON, an object that names one field twice
// included. It refuses one with no nodes, or with over 2,000 nodes and edges; a field that is missing or isn't as
// the format says, null included; a type of node that the format lacks; an id that two nodes or two edges share;
// an edge to a node that isn't there; a position past a million pixels from 0; and a width or height that is under
// 1 or past a million. It also refuses one that would take too long to draw: a page of over 5 MB, or Markdown that
// nests too deep or crowds too much into one paragraph or into the board's tables. An error about a node or an edge
// names it by its id, or by its place from 1 when it has none.
//
// Its note names what won't show: an image in a text that isn't a data: URL of an image type, a group's background
// image, and a color that is neither "1" to "6" nor of the form #rrggbb. It doesn't decode the images.
//
// # The page
//
// Show refuses what Check refuses. Its page is as large as the board and a margin, and scrolls in its window, with
// every node at its own place and size and a later one over an earlier one. A text that is longer than its node
// scrolls inside it. A file shows as its path and a link as its address. An edge whose side isn't given takes the
// nearest one that the other node leaves clear, and its line passes under the nodes and its label over them. A
// color too light to see on white is drawn darker. When no node is near the top left corner, where the page opens,
// a link there goes to the nearest.
//
// A screen reader is read the nodes in the file's order, and then each edge as a sentence. The page has no script
// and loads nothing, and its own Content-Security-Policy allows only its style and data: images. HTML in a text
// shows as text, except that comments aren't shown. Only http:, https:, and mailto: links can be followed.
func Type() artifact.Type {
	return artifact.Type{
		Media:  "application/vnd.jsoncanvas+json",
		Suffix: ".canvas",
		Create: `A whiteboard in JSON Canvas 1.0, with a name that ends in .canvas: {"nodes": [...], "edges": [...]}. ` +
			`Each node has an id, a type, and x, y, width, and height in pixels, y growing downward. By type it also has text, in Markdown; ` +
			`file, a path; link, whose field is url; or group, whose label is optional and which goes before the nodes inside it. ` +
			`Each edge has an id, fromNode, and toNode, and may have a label. A color is "1" to "6" or "#rrggbb". ` +
			`Size a text node for its text, at 8 pixels a character and 24 a line plus 30 each way, and never overlap nodes: ` +
			`leave 100 between them, and 40 inside a group's edges.`,
		Check: check,
		Show:  show,
	}
}

func check(data []byte) (string, error) {
	b, err := read(data)
	if err != nil {
		return "", err
	}
	drawn, err := draw(b)
	if err != nil {
		return "", err
	}
	var notes []string
	if note := markdown.ImageNote(drawn.missing); note != "" {
		notes = append(notes, note)
	}
	if len(b.backgrounds) > 0 {
		notes = append(notes, fmt.Sprintf("Expect %s not to show when the file is opened: %s. "+
			"To show a picture, put it in a text node, as a data: URL of an image type, and save it again.",
			these(b.backgrounds, "background image"), markdown.List(b.backgrounds)))
	}
	if len(b.colors) > 0 {
		notes = append(notes, fmt.Sprintf(`Expect %s not to show when the file is opened: %s. `+
			`Use "1" to "6", or a color such as "#1a7f37", and save it again.`, these(b.colors, "color"), markdown.List(b.colors)))
	}
	return strings.Join(notes, " "), nil
}

func these(values []string, what string) string {
	if len(values) == 1 {
		return "this " + what
	}
	return "these " + what + "s"
}

func show(data []byte) ([]byte, error) {
	b, err := read(data)
	if err != nil {
		return nil, err
	}
	drawn, err := draw(b)
	if err != nil {
		return nil, err
	}
	return drawn.page, nil
}

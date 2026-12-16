package markdown

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Drawing is a text drawn as HTML.
type Drawing struct {
	// Parts are the HTML of each part, which is empty when nothing in it shows.
	Parts []string
	// Title is the text of the first heading, escaped for HTML, or nothing when there is none.
	Title string
	// Missing are the addresses of the images that aren't shown, each once, in the order they are named.
	Missing []string
	// Blank reports that the text has nothing to read or to look at.
	Blank bool
}

// Split draws source, valid UTF-8 whose lines end in a line feed, as HTML, cut into parts at each line of dashes
// that CommonMark reads as a thematic break outside any list or quote. One of asterisks or underscores is drawn
// as a rule.
//
// The text is CommonMark with GitHub's tables, strikethrough, task lists, and bare links. HTML in it is drawn as
// text, except that a comment isn't drawn, unless nothing closes it. A link is followed only to an http:, https:,
// or mailto: address, and an image is drawn only from a data: URL of an image type. Any other leaves its text.
//
// The time and memory that Split takes are bounded for a text of bounded size. It fails, in words for the text's
// author, on one that nests too deep, has too many marks in one paragraph, too large a table, or too many link
// definitions together, or draws as over 5 MB, and on one that the parser panics on.
func Split(source []byte) (d Drawing, err error) {
	defer func() {
		if p := recover(); p != nil {
			d, err = Drawing{}, fmt.Errorf("the Markdown can't be read: %v", p)
		}
	}()
	b, ink := &bounds{}, &pen{missed: map[string]bool{}}
	md := newMarkdown(b, ink)
	root := md.Parser().Parse(text.NewReader(source))
	if b.err != nil {
		return Drawing{}, b.err
	}
	d.Title, d.Blank = survey(root, source)
	var part bytes.Buffer
	drawn := 0
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		if node.Kind() == ast.KindThematicBreak && source[node.Pos()] == '-' {
			d.Parts = append(d.Parts, part.String())
			part.Reset()
			continue
		}
		before := part.Len()
		if err := md.Renderer().Render(&part, source, node); err != nil {
			return Drawing{}, err
		}
		if drawn += part.Len() - before; drawn > mostDrawn {
			return Drawing{}, errTooLong
		}
	}
	d.Parts = append(d.Parts, part.String())
	d.Missing = ink.missing
	return d, nil
}

func newMarkdown(b *bounds, ink *pen) goldmark.Markdown {
	return goldmark.New(
		goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(append(parser.DefaultBlockParsers(), util.Prioritized(blockBounds{b}, 0))...),
			parser.WithInlineParsers(
				util.Prioritized(inlineBounds{b}, -1),
				util.Prioritized(parser.NewCodeSpanParser(), 100),
				util.Prioritized(parser.NewLinkParser(), 200),
				util.Prioritized(parser.NewAutoLinkParser(), 300),
				util.Prioritized(commentParser{}, 400),
				util.Prioritized(parser.NewEmphasisParser(), 500),
			),
			parser.WithParagraphTransformers(append(parser.DefaultParagraphTransformers(), util.Prioritized(paragraphBounds{b}, 0))...),
		)),
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(ink, 100))),
	)
}

func survey(root ast.Node, source []byte) (title string, blank bool) {
	blank = true
	headed := false
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Heading:
			if !headed {
				title, headed = plain(n, source), true
			}
		case *ast.Text:
			blank = blank && util.IsBlank(n.Segment.Value(source))
		case *ast.AutoLink, *ast.Image:
			blank = false
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			blank = blank && util.IsBlank(n.Lines().Value(source))
		case *ast.HTMLBlock:
			blank = blank && util.IsBlank(shownHTML(n, source))
		}
		return ast.WalkContinue, nil
	})
	return title, blank
}

var errTooLong = errors.New("the Markdown draws as a page of over 5 MB; make it shorter, with fewer links to long addresses and less nesting")

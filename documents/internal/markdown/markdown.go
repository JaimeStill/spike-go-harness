package markdown

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var errTooLong = errors.New("the Markdown draws as a page of over 5 MB; make it shorter, with fewer links to long addresses and less nesting")

// Drawing is a text drawn as HTML.
type Drawing struct {
	// Parts are the HTML of each part, which is empty when nothing in it shows.
	Parts []template.HTML
	// Title is the text of the first heading, not escaped, or nothing when there is none.
	Title string
	// Lead is the text of the first paragraph, heading, or table cell that has any, not escaped.
	Lead string
	// Missing are the addresses of the images that aren't shown, each once, in the order they are named. What is
	// drawn by Page.Draw leaves out those that the page missed before.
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
func Split(source []byte) (Drawing, error) { return NewPage().draw(source, true) }

// Page draws many texts that one page holds, and bounds them together. It isn't safe for concurrent use.
type Page struct {
	bounds *bounds
	ink    *pen
	md     goldmark.Markdown
	drawn  int
}

// NewPage returns a Page with nothing drawn.
func NewPage() *Page {
	b, ink := &bounds{}, &pen{missed: map[string]bool{}}
	return &Page{bounds: b, ink: ink, md: newMarkdown(b, ink)}
}

// Draw draws source as Split does, except that it doesn't cut it: the Drawing has one part, where a line of dashes
// is a rule too. What Split bounds in a text, Draw bounds in all that the page has drawn. After Draw fails, the
// page draws no more.
func (p *Page) Draw(source []byte) (Drawing, error) { return p.draw(source, false) }

func (p *Page) draw(source []byte, cut bool) (d Drawing, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			d, err = Drawing{}, fmt.Errorf("the Markdown can't be read: %v", cause)
		}
	}()
	root := p.md.Parser().Parse(text.NewReader(source))
	if p.bounds.err != nil {
		return Drawing{}, p.bounds.err
	}
	d = survey(root, source)
	named := len(p.ink.missing)
	var part bytes.Buffer
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		if cut && node.Kind() == ast.KindThematicBreak && source[node.Pos()] == '-' {
			d.Parts = append(d.Parts, template.HTML(part.String()))
			part.Reset()
			continue
		}
		before := part.Len()
		if err := p.md.Renderer().Render(&part, source, node); err != nil {
			return Drawing{}, err
		}
		if p.drawn += part.Len() - before; p.drawn > mostDrawn {
			return Drawing{}, errTooLong
		}
	}
	d.Parts = append(d.Parts, template.HTML(part.String()))
	d.Missing = p.ink.missing[named:]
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

func survey(root ast.Node, source []byte) Drawing {
	d := Drawing{Blank: true}
	headed := false
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Heading:
			if !headed {
				d.Title, headed = plain(n, source), true
			}
		case *ast.Text:
			if util.IsBlank(n.Segment.Value(source)) {
				break
			}
			d.lead(n, source)
		case *ast.AutoLink:
			d.lead(n, source)
		case *ast.Image:
			d.Blank = false
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			d.Blank = d.Blank && util.IsBlank(n.Lines().Value(source))
		case *ast.HTMLBlock:
			d.Blank = d.Blank && util.IsBlank(shownHTML(n, source))
		}
		return ast.WalkContinue, nil
	})
	return d
}

func (d *Drawing) lead(node ast.Node, source []byte) {
	d.Blank = false
	if d.Lead == "" {
		d.Lead = plain(blockOf(node), source)
	}
}

func blockOf(node ast.Node) ast.Node {
	for node.Type() == ast.TypeInline {
		node = node.Parent()
	}
	return node
}

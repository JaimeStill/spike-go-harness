package markdown

import (
	"bytes"
	"fmt"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

const (
	mostDrawn       = 5_000_000
	mostOpen        = 40
	mostMarks       = 1000
	mostMarkLines   = 5_000_000
	mostDefinitions = 1000
	mostCells       = 50_000
	mostPipes       = 1000
	mostScheme      = 64
)

type bounds struct {
	err   error
	block ast.Node
	marks int
	lines int
	cells int
	pipes int
}

func (b *bounds) refuse(format string, args ...any) {
	if b.err == nil {
		b.err = fmt.Errorf(format, args...)
	}
}

type blockBounds struct{ *bounds }

func (blockBounds) Trigger() []byte { return []byte(">-+*0123456789") }

func (b blockBounds) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	if len(pc.OpenedBlocks()) >= mostOpen {
		b.refuse("the lists and quotes nest more than %d deep; nest them less", mostOpen/2)
	}
	if b.err == nil || parent.Kind() == ast.KindList {
		return nil, parser.NoChildren
	}
	reader.AdvanceToEOL()
	return ast.NewThematicBreak(), parser.NoChildren
}

func (blockBounds) Continue(ast.Node, text.Reader, parser.Context) parser.State { return parser.Close }

func (blockBounds) Close(ast.Node, text.Reader, parser.Context) {}

func (blockBounds) CanInterruptParagraph() bool { return true }

func (blockBounds) CanAcceptIndentedLine() bool { return false }

type inlineBounds struct{ *bounds }

func (inlineBounds) Trigger() []byte { return []byte("*_~[]!<`") }

func (b inlineBounds) Parse(parent ast.Node, block text.Reader, _ parser.Context) ast.Node {
	if parent != b.block {
		b.block, b.marks = parent, 0
	}
	if b.marks++; b.marks > mostMarks {
		b.refuse("one paragraph, heading, or table cell has more than %d marks such as *, _, [, and `; "+
			"break it up, or put code in a fenced block", mostMarks)
	}
	if b.lines += parent.Lines().Len(); b.lines > mostMarkLines {
		b.refuse("the paragraphs of many lines have too many marks such as *, _, [, and `; put a blank line between some of the lines")
	}
	if b.err == nil {
		return nil
	}
	block.AdvanceToEOL()
	return ast.NewString(nil)
}

type paragraphBounds struct{ *bounds }

func (b paragraphBounds) Transform(node *ast.Paragraph, reader text.Reader, _ parser.Context) {
	lines, source := node.Lines(), reader.Source()
	definitions := 0
	for i := range lines.Len() {
		line := lines.At(i)
		if bytes.Contains(line.Value(source), []byte("]:")) {
			definitions++
		}
	}
	if definitions > mostDefinitions {
		b.refuse("more than %d link definitions follow each other with no blank line; put a blank line between some", mostDefinitions)
	}
	cells, header := 0, -1
	for i := 1; i < lines.Len(); i++ {
		line := lines.At(i)
		columns := columnsOf(line.Value(source))
		if columns > 0 && header < 0 {
			header = i - 1
		}
		cells = max(cells, columns*(lines.Len()-i))
	}
	if header >= 0 {
		b.cells += cells
		b.pipes += bytes.Count(source[lines.At(header).Start:lines.At(lines.Len()-1).Stop], []byte(`\|`))
	}
	if b.cells > mostCells {
		b.refuse("the tables have more than %d cells, counting those that short rows leave out; make them smaller", mostCells)
	}
	if b.pipes > mostPipes {
		b.refuse(`the tables have more than %d escaped pipes, \|; make them smaller`, mostPipes)
	}
	if b.err != nil {
		node.Parent().RemoveChild(node.Parent(), node)
	}
}

func columnsOf(line []byte) int {
	line = bytes.TrimSpace(line)
	if len(bytes.Trim(line, "-|: \t\f\v")) > 0 || bytes.IndexByte(line, '-') < 0 || !bytes.ContainsAny(line, "|:") {
		return 0
	}
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	return bytes.Count(line, []byte("|")) + 1
}

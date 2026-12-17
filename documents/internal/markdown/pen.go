package markdown

import (
	"bufio"
	"bytes"
	gohtml "html"
	"html/template"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type commentParser struct{}

func (commentParser) Trigger() []byte { return []byte("<") }

func (commentParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if !bytes.HasPrefix(line, commentOpens) {
		return nil
	}
	for skipped := len("<!"); line != nil; skipped = 0 {
		if end := bytes.Index(line[skipped:], commentCloses); end >= 0 {
			block.Advance(skipped + end + len(commentCloses))
			return ast.NewString(nil)
		}
		block.AdvanceLine()
		line, _ = block.PeekLine()
	}
	return nil
}

var (
	commentOpens  = []byte("<!--")
	commentCloses = []byte("-->")
)

func shownHTML(n *ast.HTMLBlock, source []byte) []byte {
	raw := n.Lines().Value(source)
	if n.HasClosure() {
		raw = append(raw, n.ClosureLine.Value(source)...)
	}
	var shown []byte
	for {
		before, _, found := bytes.Cut(raw, commentOpens)
		if !found {
			return append(shown, raw...)
		}
		_, after, closed := bytes.Cut(raw[len(before)+len("<!"):], commentCloses)
		if !closed {
			return append(shown, raw...)
		}
		shown, raw = append(shown, before...), after
	}
}

func plain(node ast.Node, source []byte) string {
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	writeText(w, source, node)
	_ = w.Flush()
	return gohtml.UnescapeString(b.String())
}

func writeText(w util.BufWriter, source []byte, node ast.Node) {
	_ = ast.Walk(node, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Text:
			if n.IsRaw() {
				html.DefaultWriter.RawWrite(w, n.Segment.Value(source))
			} else {
				html.DefaultWriter.Write(w, n.Segment.Value(source))
			}
			if n.SoftLineBreak() || n.HardLineBreak() {
				_ = w.WriteByte(' ')
			}
		case *ast.AutoLink:
			html.DefaultWriter.RawWrite(w, n.Label(source))
		}
		return ast.WalkContinue, nil
	})
}

type pen struct {
	spent   int
	missed  map[string]bool
	missing []string
}

func (p *pen) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(ast.KindLink, p.link)
	r.Register(ast.KindAutoLink, p.autoLink)
	r.Register(ast.KindImage, p.image)
	r.Register(ast.KindHTMLBlock, p.html)
	r.Register(ast.KindCodeBlock, p.code)
	r.Register(ast.KindFencedCodeBlock, p.code)
	r.Register(extast.KindTable, p.table)
}

func (p *pen) spend(address, title []byte) error {
	if p.spent += len(address) + len(title); p.spent > mostDrawn {
		return errTooLong
	}
	return nil
}

func (p *pen) link(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link)
	if !followed(n.Destination) {
		return ast.WalkContinue, nil
	}
	if !entering {
		_, _ = w.WriteString("</a>")
		return ast.WalkContinue, nil
	}
	if err := p.spend(n.Destination, n.Title); err != nil {
		return ast.WalkStop, err
	}
	openLink(w, util.URLEscape(n.Destination, true))
	writeTitle(w, n.Title)
	_ = w.WriteByte('>')
	return ast.WalkContinue, nil
}

func (p *pen) autoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	address := n.URL(source)
	if n.AutoLinkType == ast.AutoLinkEmail && !startsWith(address, "mailto:") {
		address = append([]byte("mailto:"), address...)
	}
	safe := allowed(address)
	if safe {
		openLink(w, util.URLEscape(address, false))
		_ = w.WriteByte('>')
	}
	html.DefaultWriter.RawWrite(w, n.Label(source))
	if safe {
		_, _ = w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

// Link draws a bare address as the Markdown of a text draws one: escaped for HTML, and followed only to an http:,
// https:, or mailto: address.
func Link(address string) template.HTML {
	text := string(util.EscapeHTML([]byte(address)))
	if !allowed([]byte(address)) {
		return template.HTML(text)
	}
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	openLink(w, util.URLEscape([]byte(address), false))
	_, _ = w.WriteString(">" + text + "</a>")
	_ = w.Flush()
	return template.HTML(b.String())
}

func openLink(w util.BufWriter, address []byte) {
	_, _ = w.WriteString(`<a rel="noreferrer" href="`)
	_, _ = w.Write(util.EscapeHTML(address))
	_ = w.WriteByte('"')
}

func writeTitle(w util.BufWriter, title []byte) {
	if len(title) == 0 {
		return
	}
	_, _ = w.WriteString(` title="`)
	html.DefaultWriter.Write(w, title)
	_ = w.WriteByte('"')
}

func (p *pen) image(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Image)
	if err := p.spend(n.Destination, n.Title); err != nil {
		return ast.WalkStop, err
	}
	if startsWith(n.Destination, "data:image/") {
		_, _ = w.WriteString(`<img src="`)
		_, _ = w.Write(util.EscapeHTML(util.URLEscape(n.Destination, true)))
		_, _ = w.WriteString(`" alt="`)
		writeText(w, source, n)
		_ = w.WriteByte('"')
		writeTitle(w, n.Title)
		_ = w.WriteByte('>')
		return ast.WalkSkipChildren, nil
	}
	if address := string(n.Destination); !p.missed[address] {
		p.missed[address] = true
		p.missing = append(p.missing, address)
	}
	_, _ = w.WriteString(`<span class="missing">Image not shown`)
	if n.HasChildren() {
		_, _ = w.WriteString(": ")
		writeText(w, source, n)
	}
	_, _ = w.WriteString("</span>")
	return ast.WalkSkipChildren, nil
}

func (p *pen) html(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	if shown := bytes.TrimSpace(shownHTML(node.(*ast.HTMLBlock), source)); len(shown) > 0 {
		_, _ = w.WriteString(`<p class="html">`)
		html.DefaultWriter.RawWrite(w, shown)
		_, _ = w.WriteString("</p>\n")
	}
	return ast.WalkContinue, nil
}

func (p *pen) code(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<pre tabindex="0"><code>`)
		for i := range node.Lines().Len() {
			line := node.Lines().At(i)
			html.DefaultWriter.RawWrite(w, line.Value(source))
		}
		_, _ = w.WriteString("</code></pre>\n")
	}
	return ast.WalkContinue, nil
}

func (p *pen) table(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<div class="table" role="group" aria-label="Table" tabindex="0"><table>` + "\n")
	} else {
		_, _ = w.WriteString("</table></div>\n")
	}
	return ast.WalkContinue, nil
}

func followed(address []byte) bool {
	return allowed(util.URLEscape(address[:min(len(address), mostScheme)], true))
}

func allowed(address []byte) bool {
	return startsWith(address, "http://") || startsWith(address, "https://") || startsWith(address, "mailto:")
}

func startsWith(b []byte, prefix string) bool {
	return len(b) >= len(prefix) && bytes.EqualFold(b[:len(prefix)], []byte(prefix))
}

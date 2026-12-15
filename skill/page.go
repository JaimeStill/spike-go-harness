package skill

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
)

const (
	maxHeading  = 200
	maxHeadings = 4_000
)

type place struct {
	line, column int
}

type page struct {
	from     place
	last     place
	next     place
	text     string
	replaced bool
}

func readPage(r *bufio.Reader, from place, limit int) (page, error) {
	if err := skipTo(r, from); err != nil {
		return page{}, err
	}
	p := page{from: from}
	var text strings.Builder
	at, size := from, 0
	lineStart, replacedAbove := 0, false
	for taken := 0; limit == 0 || taken < limit; {
		c, width, err := r.ReadRune()
		if errors.Is(err, io.EOF) {
			p.last = place{line: at.line}
			if text.Len() == lineStart {
				p.last.line--
			}
			p.text = text.String()
			return p, nil
		}
		if err != nil {
			return page{}, err
		}
		if size++; size > maxShown {
			p.next = place{at.line, 1}
			p.last = place{line: at.line - 1}
			p.text = text.String()[:lineStart]
			if lineStart == 0 {
				p.next, p.last, p.text = at, place{at.line, at.column - 1}, text.String()
			} else {
				p.replaced = replacedAbove
			}
			return p, nil
		}
		p.replaced = p.replaced || c == utf8.RuneError && width == 1
		text.WriteRune(c)
		at.column++
		if c == '\n' {
			at = place{at.line + 1, 1}
			lineStart, replacedAbove = text.Len(), p.replaced
			taken++
		}
	}
	p.last, p.text = place{line: at.line - 1}, text.String()
	if _, err := r.Peek(1); !errors.Is(err, io.EOF) {
		p.next = at
	}
	return p, nil
}

func skipTo(r *bufio.Reader, from place) error {
	for passed := range from.column - 1 {
		c, _, err := r.ReadRune()
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if err != nil || c == '\n' {
			return fmt.Errorf("column %d is past the end of line %d, which has %d characters", from.column, from.line, passed)
		}
	}
	if _, err := r.Peek(1); from.column > 1 && errors.Is(err, io.EOF) {
		return fmt.Errorf("column %d is past the end of line %d, which has %d characters", from.column, from.line, from.column-1)
	}
	return nil
}

func (p page) cut() bool { return p.next != place{} }

func (p page) span() string {
	var b strings.Builder
	fmt.Fprintf(&b, "lines %d to %d", p.from.line, p.last.line)
	if p.from.line == p.last.line {
		b.Reset()
		fmt.Fprintf(&b, "line %d", p.from.line)
	}
	if p.from.column > 1 {
		fmt.Fprintf(&b, ", from character %d of line %d", p.from.column, p.from.line)
	}
	if p.last.column > 0 {
		fmt.Fprintf(&b, ", up to character %d of line %d", p.last.column, p.last.line)
	}
	return b.String()
}

func (p page) framed(what string) string {
	mark := p.mark()
	return filetext.Join(
		fmt.Sprintf("%s, %s. The file's text is all that stands between the two lines that read %s.", what, p.span(), mark),
		mark, p.text, mark, filetext.InvalidNote(p.replaced))
}

func (p page) mark() string {
	sum := sha256.Sum256([]byte(p.text))
	for {
		mark := "===== " + hex.EncodeToString(sum[:8]) + " ====="
		if !strings.Contains(p.text, mark) {
			return mark
		}
		sum = sha256.Sum256(sum[:])
	}
}

type outline struct {
	after    int
	line     int
	start    []byte
	begun    bool
	fence    string
	headings capped
}

func (o *outline) Write(p []byte) (int, error) {
	for line := range bytes.Lines(p) {
		text, ended := bytes.CutSuffix(line, []byte("\n"))
		o.begun = true
		o.start = append(o.start, text[:min(len(text), maxHeading*utf8.UTFMax-len(o.start))]...)
		if ended {
			o.end()
		}
	}
	return len(p), nil
}

var (
	headingLine = regexp.MustCompile(`^ {0,3}#{1,6}([ \t\r]|$)`)
	fenceLine   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})([^\r]*)")
)

func (o *outline) end() {
	if !o.begun {
		return
	}
	o.line++
	text := string(o.start)
	fence := fenceLine.FindStringSubmatch(text)
	switch {
	case o.fence != "":
		if fence != nil && strings.HasPrefix(fence[1], o.fence) && strings.TrimSpace(fence[2]) == "" {
			o.fence = ""
		}
	case fence != nil && (fence[1][0] == '~' || !strings.Contains(fence[2], "`")):
		o.fence = fence[1]
	case o.line > o.after && headingLine.MatchString(text):
		o.headings.add(fmt.Sprintf("line %d: %s", o.line, cut(oneLine(text), maxHeading)))
	}
	o.start, o.begun = o.start[:0], false
}

type capped struct {
	most    int
	lines   strings.Builder
	size    int
	without int
}

func (c *capped) add(line string) {
	line = "- " + line + "\n"
	if c.size += utf8.RuneCountInString(line); c.size > c.most {
		c.without++
		return
	}
	c.lines.WriteString(line)
}

func (c *capped) String() string {
	if c.without == 0 {
		return c.lines.String()
	}
	return c.lines.String() + fmt.Sprintf("- and %d more\n", c.without)
}

package toolkit

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	shownStart  = 16 << 10
	shownEnd    = 16 << 10
	replacement = "�"
)

type excerpt struct {
	head  []byte
	tail  []byte
	size  int64
	lines int
	ended bool
}

type gap struct {
	from, to   int
	bytes      int64
	start, end bool
}

func (e *excerpt) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	e.size += int64(len(p))
	e.lines += bytes.Count(p, []byte("\n"))
	e.ended = p[len(p)-1] == '\n'
	rest := p
	if room := shownStart - len(e.head); room > 0 {
		n := min(room, len(rest))
		e.head = append(e.head, rest[:n]...)
		rest = rest[n:]
	}
	e.tail = append(e.tail, rest...)
	if len(e.tail) > 4*shownEnd {
		e.tail = append(e.tail[:0], e.tail[len(e.tail)-shownEnd:]...)
	}
	return len(p), nil
}

func (e *excerpt) text(describe func(gap) string) (text string, replaced bool) {
	if e.size <= shownStart+shownEnd {
		return valid(append(e.head, e.tail...))
	}
	head, tail := e.head, e.tail[len(e.tail)-shownEnd:]
	g := gap{start: true, end: true}
	if i := bytes.LastIndexByte(head, '\n'); i >= 0 {
		head, g.start = head[:i+1], false
	} else {
		head = wholeEnd(head)
	}
	if i := bytes.IndexByte(tail, '\n'); i >= 0 && i < len(tail)-1 {
		tail, g.end = tail[i+1:], false
	} else {
		tail = wholeStart(tail)
	}
	total, shown := e.lines, bytes.Count(tail, []byte("\n"))
	if !e.ended {
		total, shown = total+1, shown+1
	}
	if g.end {
		shown--
	}
	g.from, g.to = bytes.Count(head, []byte("\n"))+1, total-shown
	g.bytes = e.size - int64(len(head)+len(tail))
	start, startReplaced := valid(head)
	end, endReplaced := valid(tail)
	return strings.TrimSuffix(start, "\n") + "\n[... " + describe(g) + " ...]\n" + end, startReplaced || endReplaced
}

func valid(b []byte) (string, bool) {
	if utf8.Valid(b) {
		return string(b), false
	}
	return string(bytes.ToValidUTF8(b, []byte(replacement))), true
}

func invalidNote(replaced bool) string {
	if !replaced {
		return ""
	}
	return "[bytes that aren't valid UTF-8 are shown as " + replacement + "]"
}

func wholeEnd(b []byte) []byte {
	for i := 1; i < utf8.UTFMax && i <= len(b); i++ {
		if c := b[len(b)-i]; utf8.RuneStart(c) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return b[:len(b)-i]
			}
			break
		}
	}
	return b
}

func wholeStart(b []byte) []byte {
	for i := 0; i < utf8.UTFMax && i < len(b); i++ {
		if utf8.RuneStart(b[i]) {
			return b[i:]
		}
	}
	return b
}

func unseenLines(g gap) string {
	return fmt.Sprintf("%d lines not shown", g.to-g.from+1)
}

func label(name string) string {
	if strings.ContainsFunc(name, unicode.IsControl) {
		return strconv.Quote(name)
	}
	return strings.ToValidUTF8(name, replacement)
}

func joined(parts ...string) string {
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte('\n')
		}
		b.WriteString(part)
	}
	return b.String()
}

type skips struct {
	restricted int
	unreadable int
	binary     int
	links      int
	special    int
	unvisited  bool
}

func (s *skips) add(err error) {
	if _, ok := errors.AsType[refusal](err); ok {
		s.restricted++
		return
	}
	s.unreadable++
}

func (s *skips) note() string {
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{
		{s.restricted, "restricted"},
		{s.unreadable, "unreadable"},
		{s.binary, "binary"},
		{s.links, "links, which aren't followed"},
		{s.special, "neither files nor directories"},
	} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.what))
		}
	}
	var notes []string
	if len(parts) > 0 {
		notes = append(notes, "[skipped: "+strings.Join(parts, "; ")+"]")
	}
	if s.unvisited {
		notes = append(notes, fmt.Sprintf("[stopped after %d entries, with more left; name a smaller directory]", maxVisited))
	}
	return strings.Join(notes, "\n")
}

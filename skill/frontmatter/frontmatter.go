package frontmatter

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/loaderlimits"
)

const (
	byteOrderMark = "\xef\xbb\xbf"

	maxBytes   = 64 << 10
	maxDepth   = 100
	maxAliased = 1000
)

var (
	errNone   = errors.New("frontmatter: the file doesn't start with a line of ---")
	errOpen   = errors.New("frontmatter: no line of --- closes the header")
	errLength = fmt.Errorf("frontmatter: the header is longer than %d bytes", maxBytes)
)

// Read decodes into into, as yaml.Load does, the header that r starts with: one YAML document between a first
// line of --- and the next such line. It returns how many lines the header takes, both of those included, and
// leaves r at the line after it, where the body starts, so the body's first line is the file's line lines+1. A
// byte order mark ahead of the header, and spaces after either ---, are ignored.
//
// It is an error when r doesn't start with a line of ---, when no such line closes the header, when the
// header isn't one YAML document that fits into, when it repeats a key, or when it passes a limit: 64 KiB,
// its two lines of --- included, 100 levels of nesting, or 1,000 values reached through aliases. No more than
// the 64 KiB, and what r buffers, is read to find that out. After an error, into may be partly filled, and r
// is left anywhere.
func Read(r *bufio.Reader, into any) (lines int, err error) {
	if mark, _ := r.Peek(len(byteOrderMark)); string(mark) == byteOrderMark {
		if _, err := r.Discard(len(mark)); err != nil {
			return 0, fmt.Errorf("frontmatter: %w", err)
		}
	}
	h := header{r: r}
	first, err := h.line()
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	if !fence(first) {
		return 0, errNone
	}
	start := len(h.read)
	for lines = 2; ; lines++ {
		line, err := h.line()
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if fence(line) {
			document := h.read[start : len(h.read)-len(line)]
			return lines, decode(document, into)
		}
		if err != nil {
			return 0, errOpen
		}
	}
}

type header struct {
	r    *bufio.Reader
	read []byte
}

func (h *header) line() ([]byte, error) {
	start := len(h.read)
	for {
		part, err := h.r.ReadSlice('\n')
		if len(h.read)+len(part) > maxBytes {
			return nil, errLength
		}
		h.read = append(h.read, part...)
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case err != nil && !errors.Is(err, io.EOF):
			return nil, fmt.Errorf("frontmatter: %w", err)
		}
		return h.read[start:], err
	}
}

func fence(line []byte) bool {
	return string(bytes.TrimRight(line, " \t\r\n")) == "---"
}

func decode(document []byte, into any) error {
	limits := loaderlimits.New(loaderlimits.DepthValue(maxDepth), loaderlimits.AliasValue(maxAliased))
	if err := yaml.Load(document, into, yaml.WithPlugin(limits)); err != nil {
		return fmt.Errorf("frontmatter: %w", err)
	}
	return nil
}

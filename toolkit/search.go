package toolkit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	maxMatches  = 200
	maxLine     = 1 << 20
	shownLine   = 300
	beforeMatch = 100
	binaryProbe = 8 << 10
)

type searchArguments struct {
	located
	Pattern string `json:"pattern"`
	Name    string `json:"name,omitzero"`
}

func (a *searchArguments) check(home string) error {
	if a.Pattern == "" {
		return errors.New("pattern is missing")
	}
	if _, err := regexp.Compile(a.Pattern); err != nil {
		return fmt.Errorf("pattern isn't a Go regular expression: %w", err)
	}
	if _, err := filepath.Match(a.Name, ""); err != nil || strings.Contains(a.Name, "/") {
		return fmt.Errorf("name %q isn't a pattern for a file's own name, such as *.go", a.Name)
	}
	return a.checkOptional(home)
}

func (t *Toolkit) searchTool() tool.Tool {
	return define(t, "search", tool.Tool{
		Name: "fs_search",
		Description: "Searches the contents of a file, or of every file below a directory, line by line, and returns each matching line as path:line: text. " +
			fmt.Sprintf("It stops at %d matches. It follows no link in the directory, and skips binary files and restricted places.", maxMatches),
		Parameters: jsontext.Value(`{"type":"object","properties":{` +
			`"pattern":{"type":"string","description":"A Go (RE2) regular expression, matched within one line. Start it with (?i) to ignore case."},` +
			`"path":{"type":"string","description":"The file or directory to search: absolute, in ~/, or relative to your space, the session's own directory. Omit to search your space."},` +
			`"name":{"type":"string","description":"Search only files whose own name matches this pattern, such as *.go."}},` +
			`"required":["pattern"],"additionalProperties":false}`),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
	}, search)
}

type searcher struct {
	scope   *scope
	pattern *regexp.Regexp
	shown   excerpt
	matches int
	files   int
	skips   skips
	cut     int
}

func search(ctx context.Context, s *scope, a searchArguments) (string, error) {
	pattern, err := regexp.Compile(a.Pattern)
	if err != nil {
		return "", err
	}
	found, err := s.find(ctx, a.Path, true)
	if err != nil {
		return "", err
	}
	defer found.close()
	if found.info == nil {
		return "", found.absent()
	}
	sr := &searcher{scope: s, pattern: pattern}
	if found.self == nil {
		f, err := found.open()
		if err != nil {
			return "", err
		}
		err = sr.file(ctx, f, found.path)
		if err != nil && !errors.Is(err, errFull) {
			return "", err
		}
		return sr.result(), nil
	}
	err = s.each(ctx, found.self, -1, &sr.skips, func(e entry) error {
		if e.closed != nil {
			sr.skips.restricted++
			return nil
		}
		if e.info.IsDir() {
			return nil
		}
		if a.Name != "" {
			if ok, _ := filepath.Match(a.Name, e.name); !ok {
				return nil
			}
		}
		switch {
		case e.info.Mode()&fs.ModeSymlink != 0:
			sr.skips.links++
			return nil
		case !e.info.Mode().IsRegular():
			sr.skips.special++
			return nil
		}
		f, err := s.open(e.dir, e.name, e.info)
		if err != nil {
			sr.skips.add(err)
			return nil
		}
		err = sr.file(ctx, f, e.path)
		if err != nil && ctx.Err() == nil && !errors.Is(err, errFull) {
			sr.skips.unreadable++
			return nil
		}
		return err
	})
	if err != nil && !errors.Is(err, errFull) {
		return "", err
	}
	return sr.result(), nil
}

func (sr *searcher) result() string {
	text, _ := sr.shown.text(func(g gap) string { return unseenLines(g) + "; narrow the search to see them" })
	if sr.matches == 0 {
		text = fmt.Sprintf("[no match in %d files]", sr.files)
	}
	var full, cut string
	if sr.matches == maxMatches {
		full = fmt.Sprintf("[stopped at %d matches; narrow the pattern, the path, or the name]", maxMatches)
	}
	if sr.cut > 0 {
		cut = fmt.Sprintf("[%d lines were searched only in their first %d bytes]", sr.cut, maxLine)
	}
	return joined(text, full, cut, sr.skips.note())
}

func (sr *searcher) file(ctx context.Context, f *os.File, path string) error {
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(f, readBuffer)
	start, err := r.Peek(binaryProbe)
	if err != nil && !errors.Is(err, io.EOF) {
		return cause(err)
	}
	if bytes.IndexByte(start, 0) >= 0 {
		sr.skips.binary++
		return nil
	}
	sr.files++
	name := label(sr.scope.show(path))
	var line []byte
	for number := 1; ; number++ {
		var whole, last bool
		line, whole, last, err = nextLine(ctx, r, line[:0])
		if err != nil {
			return err
		}
		if last && len(line) == 0 {
			return nil
		}
		if !whole {
			sr.cut++
		}
		if at := sr.pattern.FindIndex(line); at != nil {
			sr.matches++
			_, _ = fmt.Fprintf(&sr.shown, "%s:%d: %s\n", name, number, window(line, at[0]))
			if sr.matches == maxMatches {
				return errFull
			}
		}
		if last {
			return nil
		}
	}
}

func nextLine(ctx context.Context, r *bufio.Reader, line []byte) (_ []byte, whole, last bool, err error) {
	whole = true
	for {
		if err := ctx.Err(); err != nil {
			return line, whole, false, err
		}
		part, err := r.ReadSlice('\n')
		if room := maxLine - len(line); len(part) > room {
			part, whole = part[:room], false
		}
		line = append(line, part...)
		switch {
		case err == nil, errors.Is(err, io.EOF):
			line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
			return line, whole, err != nil, nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return line, whole, false, cause(err)
		}
	}
}

func window(line []byte, match int) string {
	before, after := "", ""
	if len(line) > shownLine {
		from := min(max(0, match-beforeMatch), len(line)-shownLine)
		if from > 0 {
			before = "..."
		}
		if from+shownLine < len(line) {
			after = "..."
		}
		line = wholeEnd(wholeStart(line[from : from+shownLine]))
	}
	text, _ := valid(line)
	return before + text + after
}

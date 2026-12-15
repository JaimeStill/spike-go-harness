package frontmatter_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/JaimeStill/spike-go-harness/skill/frontmatter"
)

type header struct {
	Name string
	Text string
}

func TestReadDecodesTheHeaderAndLeavesTheBody(t *testing.T) {
	long := strings.Repeat("x", 5000)
	cases := map[string]struct {
		file  string
		want  header
		lines int
		body  string
	}{
		"plain":            {"---\nname: a\ntext: b\n---\nbody\n---\n", header{"a", "b"}, 4, "body\n---\n"},
		"windows lines":    {"---\r\nname: a\r\n---\r\nbody\r\n", header{"a", ""}, 3, "body\r\n"},
		"byte order mark":  {"\xef\xbb\xbf---\nname: a\n---\nbody", header{"a", ""}, 3, "body"},
		"spaces after":     {"--- \t\nname: a\n---  \nbody", header{"a", ""}, 3, "body"},
		"no body":          {"---\nname: a\n---", header{"a", ""}, 3, ""},
		"block of text":    {"---\ntext: |-\n  one\n  --- two\n---\n\nbody", header{"", "one\n--- two"}, 5, "\nbody"},
		"line past buffer": {"---\ntext: " + long + "\n---\nbody", header{"", long}, 3, "body"},
		"unknown field":    {"---\nname: a\nother: [1, 2]\n---\n", header{"a", ""}, 4, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := bufio.NewReaderSize(strings.NewReader(c.file), 16)
			var got header
			lines, err := frontmatter.Read(r, &got)
			if err != nil || got != c.want || lines != c.lines {
				t.Errorf("Read = %+v, %d lines, error %v; want %+v, %d lines", got, lines, err, c.want, c.lines)
			}
			if body, err := io.ReadAll(r); err != nil || string(body) != c.body {
				t.Errorf("the body is %q, error %v; want %q", body, err, c.body)
			}
		})
	}
}

func TestReadRefusesAHeaderItCantDecode(t *testing.T) {
	cases := map[string]struct{ file, want string }{
		"empty file":      {"", "doesn't start"},
		"no header":       {"# Title\n---\nname: a\n---\n", "doesn't start"},
		"four hyphens":    {"----\nname: a\n---\n", "doesn't start"},
		"never closes":    {"---\nname: a\n", "closes the header"},
		"no document":     {"---\n---\nbody", "no documents"},
		"two documents":   {"---\nname: a\n...\nname: b\n---\n", "found multiple"},
		"not YAML":        {"---\nname: a: b\n---\n", "not allowed"},
		"not a mapping":   {"---\n- a\n---\n", "cannot construct"},
		"a key repeated":  {"---\nname: a\nname: b\n---\n", "already defined"},
		"not valid UTF-8": {"---\nname: \"\xff\"\n---\n", "UTF-8"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var got header
			_, err := frontmatter.Read(bufio.NewReader(strings.NewReader(c.file)), &got)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want one with %q", err, c.want)
			}
		})
	}
}

func TestReadReturnsTheReadersError(t *testing.T) {
	boom := errors.New("disk gone")
	for _, start := range []string{"", "---\nname: a\n"} {
		r := io.MultiReader(strings.NewReader(start), iotest.ErrReader(boom))
		if _, err := frontmatter.Read(bufio.NewReader(r), &header{}); !errors.Is(err, boom) {
			t.Errorf("after %q the error is %v, want the reader's", start, err)
		}
	}
}

func expanding(levels int) string {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x]\n")
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [*a%d, *a%d]\n", i, i, i-1, i-1)
	}
	return b.String()
}

func TestReadLimitsHowDeepAndHowFarAHeaderExpands(t *testing.T) {
	nested := func(levels int) string {
		return "a: " + strings.Repeat("[", levels) + strings.Repeat("]", levels) + "\n"
	}
	cases := map[string]struct{ header, want string }{
		"few aliases":     {expanding(4), ""},
		"aliases expand":  {expanding(16), "max alias count of 1000"},
		"an alias's self": {"a: &a [*a]\n", "itself"},
		"nested":          {nested(90), ""},
		"nested too deep": {nested(110), "max depth of 100"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var got any
			_, err := frontmatter.Read(bufio.NewReader(strings.NewReader("---\n"+c.header+"---\n")), &got)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("error = %v, want %q", err, c.want)
			}
		})
	}
}

type endless struct {
	line string
	read int
}

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = e.line[(e.read+i)%len(e.line)]
	}
	e.read += len(p)
	return len(p), nil
}

func TestReadStopsAtTheLongestHeader(t *testing.T) {
	const most, buffer = 64 << 10, 4096
	for name, line := range map[string]string{"lines": "# a comment\n", "one line": "x"} {
		t.Run(name, func(t *testing.T) {
			rest := &endless{line: line}
			r := bufio.NewReaderSize(io.MultiReader(strings.NewReader("---\n"), rest), buffer)
			_, err := frontmatter.Read(r, &header{})
			if err == nil || !strings.Contains(err.Error(), "longer than 65536 bytes") {
				t.Errorf("error = %v, want one that names the limit", err)
			}
			if rest.read > most+buffer {
				t.Errorf("read %d bytes, want at most %d", rest.read, most+buffer)
			}
		})
	}
	fits := "---\nname: a\n#"
	fits += strings.Repeat("x", most-len(fits)-len("\n---\n")) + "\n---\n"
	for past, want := range map[string]bool{"": true, "x": false} {
		file := strings.Replace(fits, "#", "#"+past, 1)
		if _, err := frontmatter.Read(bufio.NewReader(strings.NewReader(file)), &header{}); (err == nil) != want {
			t.Errorf("a header of %d bytes: error %v, want it to fit: %t", len(file), err, want)
		}
	}
}

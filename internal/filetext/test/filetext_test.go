package filetext_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
)

func TestStartAndCopyPageByLine(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	text := "one\n" + long + "\nthree"
	r := filetext.NewReader(strings.NewReader(text))
	if empty, err := filetext.Start(t.Context(), r, 2); empty || err != nil {
		t.Fatalf("Start = %t, %v", empty, err)
	}
	var got strings.Builder
	if lines, partial, err := filetext.Copy(t.Context(), &got, r, 1); lines != 1 || partial || err != nil || got.String() != long+"\n" {
		t.Errorf("Copy of one line = %d, %t, %v, with %d bytes", lines, partial, err, got.Len())
	}
	got.Reset()
	if lines, partial, err := filetext.Copy(t.Context(), &got, r, -1); lines != 0 || !partial || err != nil || got.String() != "three" {
		t.Errorf("Copy of the rest = %d, %t, %v, with %q", lines, partial, err, got.String())
	}
	if _, err := filetext.Start(t.Context(), filetext.NewReader(strings.NewReader(text)), 4); err == nil || !strings.Contains(err.Error(), "it has 3 lines") {
		t.Errorf("Start past the end: error %v", err)
	}
	if empty, err := filetext.Start(t.Context(), filetext.NewReader(strings.NewReader("")), 4); !empty || err != nil {
		t.Errorf("Start of an empty file = %t, %v", empty, err)
	}
}

func TestAFailedReadIsNamedWithoutItsPath(t *testing.T) {
	boom := errors.New("boom")
	failing := func() io.Reader { return iotest.ErrReader(&fs.PathError{Op: "read", Path: "/secret", Err: boom}) }
	if _, _, err := filetext.Copy(t.Context(), io.Discard, filetext.NewReader(failing()), -1); err != boom {
		t.Errorf("Copy: error %v, want the cause alone", err)
	}
	if _, err := filetext.Binary(filetext.NewReader(failing())); err != boom {
		t.Errorf("Binary: error %v, want the cause alone", err)
	}
	done, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := filetext.Copy(done, io.Discard, filetext.NewReader(strings.NewReader("a\n")), -1); !errors.Is(err, context.Canceled) {
		t.Errorf("Copy once ctx is done: error %v", err)
	}
}

func TestBinaryIsAZeroByteNearTheStart(t *testing.T) {
	for text, want := range map[string]bool{"": false, "caf\xe9": false, "a\x00": true, strings.Repeat("a", 8<<10) + "\x00": false} {
		r := filetext.NewReader(strings.NewReader(text))
		if got, err := filetext.Binary(r); got != want || err != nil {
			t.Errorf("Binary of %d bytes = %t, %v, want %t", len(text), got, err, want)
		}
		if left, err := io.ReadAll(r); string(left) != text || err != nil {
			t.Errorf("Binary leaves %d bytes of %d", len(left), len(text))
		}
	}
}

func TestANameAndAPartEachKeepToTheirLines(t *testing.T) {
	for name, want := range map[string]string{"a b.md": "a b.md", "a\nb": `"a\nb"`, "a\xff": "a�"} {
		if got := filetext.Label(name); got != want {
			t.Errorf("Label(%q) = %q, want %q", name, got, want)
		}
	}
	if got := filetext.Join("", "a", "b\n", "", "c"); got != "a\nb\nc" {
		t.Errorf("Join = %q", got)
	}
	text, replaced := filetext.Valid([]byte("a\xff\xfe"))
	if text != "a�" || !replaced || filetext.InvalidNote(replaced) == "" || filetext.InvalidNote(false) != "" {
		t.Errorf("Valid = %q, %t", text, replaced)
	}
}

func TestACutCharacterIsDropped(t *testing.T) {
	for cut, want := range map[string]string{"": "", "ab": "ab", "aé": "aé", "a\xc3": "a", "a\xe2\x82": "a", "a\xf0\x9f\x98": "a", "a\xff": "a\xff", "a\x82": "a\x82"} {
		if got := filetext.WholeEnd([]byte(cut)); string(got) != want {
			t.Errorf("WholeEnd(%q) = %q, want %q", cut, got, want)
		}
	}
}

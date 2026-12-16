package filetext

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Replacement is the character that stands for bytes that aren't valid UTF-8.
const Replacement = "�"

const (
	bufferSize  = 64 << 10
	binaryProbe = 8 << 10
)

// NewReader returns a reader of r with the buffer that Binary needs.
func NewReader(r io.Reader) *bufio.Reader { return bufio.NewReaderSize(r, bufferSize) }

// Binary reports whether the next 8 KiB of r, which it leaves unread, hold a zero byte.
func Binary(r *bufio.Reader) (bool, error) {
	start, err := r.Peek(binaryProbe)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, cause(err)
	}
	return bytes.IndexByte(start, 0) >= 0, nil
}

// Start moves r, which is at the top of a file, to the start of a line, counted from 1. It reports whether the
// file is empty, and it is an error when a file that isn't has no such line.
func Start(ctx context.Context, r *bufio.Reader, line int) (empty bool, err error) {
	skipped, partial, err := Copy(ctx, io.Discard, r, line-1)
	if err != nil {
		return false, err
	}
	if _, err := r.Peek(1); !errors.Is(err, io.EOF) {
		return false, nil
	}
	if partial {
		skipped++
	}
	if skipped > 0 {
		return false, fmt.Errorf("offset %d is past its end; it has %d lines", line, skipped)
	}
	return true, nil
}

// Copy copies lines from r to w, at most limit of them, or all that are left when limit is below zero. It
// returns how many ended in a newline, and whether a last one without it was copied too. The error of a read is
// without the path that an fs.PathError gives.
func Copy(ctx context.Context, w io.Writer, r *bufio.Reader, limit int) (lines int, partial bool, err error) {
	for limit < 0 || lines < limit {
		if err := ctx.Err(); err != nil {
			return lines, partial, err
		}
		part, err := r.ReadSlice('\n')
		if _, werr := w.Write(part); werr != nil {
			return lines, partial, werr
		}
		switch {
		case err == nil:
			lines++
			partial = false
		case errors.Is(err, bufio.ErrBufferFull):
			partial = true
		case errors.Is(err, io.EOF):
			return lines, partial || len(part) > 0, nil
		default:
			return lines, partial, cause(err)
		}
	}
	return lines, false, nil
}

func cause(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Err
	}
	return err
}

// Valid returns b as text, with a Replacement for each run of bytes that aren't valid UTF-8, and reports
// whether there was one.
func Valid(b []byte) (text string, replaced bool) {
	if utf8.Valid(b) {
		return string(b), false
	}
	return string(bytes.ToValidUTF8(b, []byte(Replacement))), true
}

// WholeEnd returns b without the character that its end cuts short, if it does.
func WholeEnd(b []byte) []byte {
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

// InvalidNote is the line that says what Replacement stands for, or nothing when none was made.
func InvalidNote(replaced bool) string {
	if !replaced {
		return ""
	}
	return "[bytes that aren't valid UTF-8 are shown as " + Replacement + "]"
}

// Label returns name as valid UTF-8 on one line: quoted, as Go quotes a string, when it has a control character.
func Label(name string) string {
	if strings.ContainsFunc(name, unicode.IsControl) {
		return strconv.Quote(name)
	}
	return strings.ToValidUTF8(name, Replacement)
}

// Join joins the parts that aren't empty, each starting on a line of its own.
func Join(parts ...string) string {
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

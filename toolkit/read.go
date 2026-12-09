package toolkit

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"

	"github.com/JaimeStill/spike-go-harness/tool"
)

const readBuffer = 64 << 10

type readArguments struct {
	located
	Offset *int `json:"offset,omitzero"`
	Limit  *int `json:"limit,omitzero"`
}

func (a *readArguments) check(home string) error {
	if a.Offset != nil && *a.Offset < 1 {
		return errors.New("offset is less than 1, the first line")
	}
	if a.Limit != nil && *a.Limit < 1 {
		return errors.New("limit is less than 1")
	}
	return a.located.check(home)
}

func (t *Toolkit) readTool() tool.Tool {
	return define(t, "read", tool.Tool{
		Name: "fs_read",
		Description: "Reads a text file. A long result is shortened to its start and end, and says which lines are missing; " +
			"read those with offset and limit.",
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `,` +
			`"offset":{"type":"integer","minimum":1,"description":"The first line to read, counted from 1. Omit to start at the top."},` +
			`"limit":{"type":"integer","minimum":1,"description":"The most lines to read. Omit to read to the end."}},` +
			`"required":["path"],"additionalProperties":false}`),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
	}, read)
}

func read(ctx context.Context, s *scope, a readArguments) (string, error) {
	found, f, err := s.openFile(ctx, a.Path)
	if err != nil {
		return "", err
	}
	defer found.close()
	defer func() { _ = f.Close() }()

	first, limit := 1, 0
	if a.Offset != nil {
		first = *a.Offset
	}
	if a.Limit != nil {
		limit = *a.Limit
	}
	r := bufio.NewReaderSize(f, readBuffer)
	skipped, partial, err := copyLines(ctx, io.Discard, r, first-1)
	if err != nil {
		return "", err
	}
	if _, err := r.Peek(1); errors.Is(err, io.EOF) {
		if partial {
			skipped++
		}
		if skipped == 0 {
			return "[the file is empty]", nil
		}
		if first > 1 {
			return "", fmt.Errorf("offset %d is past its end; it has %d lines", first, skipped)
		}
	}
	var shown excerpt
	taken := 0
	if limit == 0 {
		_, _, err = copyLines(ctx, &shown, r, -1)
	} else {
		taken, _, err = copyLines(ctx, &shown, r, limit)
	}
	if err != nil {
		return "", err
	}
	text, replaced := shown.text(func(g gap) string {
		from, to := first+g.from-1, first+g.to-1
		missing := fmt.Sprintf("lines %d to %d, %d bytes, not shown; to read them, set offset to %d and limit to at most %d", from, to, g.bytes, from, to-from+1)
		if g.start || g.end {
			missing += "; a line too long for one result is cut, and fs_search can find text in it"
		}
		return missing
	})
	var more, odd string
	if limit > 0 && taken == limit {
		if _, err := r.Peek(1); err == nil {
			more = fmt.Sprintf("[more lines follow; to read on, set offset to %d]", first+limit)
		}
	}
	if replaced {
		odd = "[bytes that aren't valid UTF-8 are shown as " + replacement + "]"
	}
	return joined(text, more, odd), nil
}

func copyLines(ctx context.Context, w io.Writer, r *bufio.Reader, limit int) (lines int, partial bool, err error) {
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

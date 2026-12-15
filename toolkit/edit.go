package toolkit

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const maxEdited = 16 << 20

type editArguments struct {
	located
	Old string  `json:"old"`
	New *string `json:"new"`
	All bool    `json:"all,omitzero"`
}

func (a *editArguments) check(home string) error {
	switch {
	case a.Old == "":
		return errors.New("old is missing; fs_write writes a whole file")
	case a.New == nil:
		return errors.New("new is missing; set it to an empty string to remove old")
	case a.Old == *a.New:
		return errors.New("old and new are the same")
	}
	return a.located.check(home)
}

func (t *Toolkit) editTool() tool.Tool {
	return define(t, "edit", tool.Tool{
		Name: "fs_edit",
		Description: "Replaces exact text in a file and leaves the rest as it is. It refuses when old isn't in the file, or is there more than once and all isn't set. " +
			t.whereWritten(),
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `,` +
			`"old":{"type":"string","description":"The text to replace, exactly as the file has it, with enough around it to be found once."},` +
			`"new":{"type":"string","description":"The text to put in its place; empty removes it."},` +
			`"all":{"type":"boolean","description":"Replace every occurrence of old. Omit to replace the only one."}},` +
			`"required":["path","old","new"],"additionalProperties":false}`),
		Facts: tool.Facts{Confined: true},
	}, edit)
}

func edit(ctx context.Context, s *scope, a editArguments) (string, error) {
	found, err := s.findWritable(ctx, a.Path, true)
	if err != nil {
		return "", err
	}
	defer found.close()
	if err := found.replaceable(); err != nil {
		return "", err
	}
	content, err := found.load()
	if err != nil {
		return "", err
	}
	old := []byte(a.Old)
	at := bytes.Index(content, old)
	if at < 0 {
		return "", missingText(a.Old)
	}
	count := 1
	if a.All {
		count = bytes.Count(content, old)
	} else if bytes.Contains(content[at+1:], old) {
		return "", errors.New("old is in it more than once; add the text around it, or set all to replace every one")
	}
	if err := found.replace(ctx, bytes.NewReader(bytes.Replace(content, old, []byte(*a.New), count))); err != nil {
		return "", err
	}
	if count == 1 {
		return "replaced 1 occurrence in " + filetext.Label(s.show(found.path)), nil
	}
	return fmt.Sprintf("replaced %d occurrences in %s", count, filetext.Label(s.show(found.path))), nil
}

func (f *found) load() ([]byte, error) {
	file, err := f.open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	content, err := io.ReadAll(io.LimitReader(file, maxEdited+1))
	if err != nil {
		return nil, cause(err)
	}
	if len(content) > maxEdited {
		return nil, fmt.Errorf("it holds more than %d bytes, the most fs_edit takes", maxEdited)
	}
	return content, nil
}

func missingText(old string) error {
	if strings.Contains(old, filetext.Replacement) {
		return errors.New("old isn't in it; " + filetext.Replacement + " may stand for bytes that aren't valid UTF-8, so leave it out of old")
	}
	return errors.New("old isn't in it; copy the text exactly, with its spaces and line ends")
}

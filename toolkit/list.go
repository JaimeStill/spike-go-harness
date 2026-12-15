package toolkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const maxDepth = 32

type listArguments struct {
	located
	Depth *int `json:"depth,omitzero"`
}

func (a *listArguments) check(home string) error {
	if a.Depth != nil && (*a.Depth < 1 || *a.Depth > maxDepth) {
		return fmt.Errorf("depth isn't from 1 to %d", maxDepth)
	}
	return a.checkOptional(home)
}

func (t *Toolkit) listTool() tool.Tool {
	return define(t, "list", tool.Tool{
		Name: "fs_list",
		Description: "Lists a directory: each file with its size, each directory with a trailing slash, and each link with its target. " +
			"It follows no link in the directory, and names a restricted place without opening it.",
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `,` +
			fmt.Sprintf(`"depth":{"type":"integer","minimum":1,"maximum":%d,"description":"How many levels to list. Omit to list one."}},`, maxDepth) +
			`"additionalProperties":false}`),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
	}, list)
}

func list(ctx context.Context, s *scope, a listArguments) (string, error) {
	found, err := s.find(ctx, a.Path, true)
	if err != nil {
		return "", err
	}
	defer found.close()
	if found.info == nil {
		return "", found.absent()
	}
	if found.self == nil {
		return "", fmt.Errorf("%s is %s, not a directory", found.path, kind(found.info))
	}
	depth := 1
	if a.Depth != nil {
		depth = *a.Depth
	}
	var shown excerpt
	var skipped skips
	err = s.each(ctx, found.self, depth, &skipped, func(e entry) error {
		_, err := fmt.Fprintln(&shown, describe(found.path, e))
		return err
	})
	if err != nil && !errors.Is(err, errFull) {
		return "", err
	}
	if shown.size == 0 && skipped == (skips{}) {
		return "[the directory is empty]", nil
	}
	text, _ := shown.text(func(g gap) string {
		return unseenLines(g) + "; list a smaller directory, or fewer levels"
	})
	return filetext.Join(text, skipped.note()), nil
}

func describe(top string, e entry) string {
	rel, err := filepath.Rel(top, e.path)
	if err != nil {
		rel = e.path
	}
	name := filetext.Label(rel)
	switch {
	case e.info.IsDir() && e.closed != nil:
		return name + "/ (restricted)"
	case e.closed != nil:
		return name + " (restricted)"
	case e.info.IsDir():
		return name + "/"
	case e.info.Mode()&fs.ModeSymlink != 0:
		target, err := e.dir.root.Readlink(e.name)
		if err != nil {
			return name + " (a link)"
		}
		return name + " -> " + filetext.Label(target)
	case e.info.Mode().IsRegular():
		return fmt.Sprintf("%s (%d bytes)", name, e.info.Size())
	default:
		return name + " (" + kind(e.info) + ")"
	}
}

package toolkit

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type deleteArguments struct {
	located
	Recursive bool `json:"recursive,omitzero"`
}

func (t *Toolkit) deleteTool() tool.Tool {
	return define(t, "delete", tool.Tool{
		Name: "fs_delete",
		Description: "Deletes a file, an empty directory, or a link, never the link's target. It deletes a directory that holds anything only when recursive is set. " +
			"It can't be undone. " + t.whereWritten(),
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `,` +
			`"recursive":{"type":"boolean","description":"Delete a directory and everything in it."}},` +
			`"required":["path"],"additionalProperties":false}`),
		Facts: tool.Facts{Confined: true, Destructive: true},
	}, remove)
}

func remove(ctx context.Context, s *scope, a deleteArguments) (string, error) {
	found, err := s.findWritable(ctx, a.Path, false)
	if err != nil {
		return "", err
	}
	defer found.close()
	if found.info == nil {
		return "", found.absent()
	}
	if err := s.deletable(found.path); err != nil {
		return "", err
	}
	if found.self != nil && !a.Recursive {
		held, err := s.children(ctx, found.self, 1)
		if err != nil {
			return "", cause(err)
		}
		if len(held) > 0 {
			return "", fmt.Errorf("%s is a directory that isn't empty; set recursive to delete everything in it", found.path)
		}
		if err := found.dir.root.Remove(found.name); err != nil {
			return "", cause(err)
		}
		return "deleted the empty directory " + filetext.Label(s.show(found.path)), nil
	}
	deleted := 0
	if err := s.removeTree(ctx, found.dir, found.name, found.info, &deleted); err != nil {
		if deleted > 0 {
			return "", fmt.Errorf("%w; %d entries in it were deleted first", err, deleted)
		}
		return "", err
	}
	if found.self != nil {
		return fmt.Sprintf("deleted %s and the %d entries in it", filetext.Label(s.show(found.path)), deleted-1), nil
	}
	return fmt.Sprintf("deleted %s, %s", filetext.Label(s.show(found.path)), kind(found.info)), nil
}

func (s *scope) deletable(path string) error {
	for _, w := range s.places.write {
		if within(path, w.given) || within(path, w.real) {
			return refusal(fmt.Sprintf("%s is or holds %s, a place the host gave you to write in", path, w.real))
		}
	}
	if within(path, s.path) {
		return refusal(fmt.Sprintf("%s is or holds your space", path))
	}
	for i := range s.spots {
		if !within(path, s.spots[i].path) {
			continue
		}
		if _, err := os.Lstat(s.spots[i].path); err == nil {
			return refusal(fmt.Sprintf("%s holds a restricted place, %s: %s", path, s.spots[i].path, s.spots[i].why))
		}
	}
	return nil
}

func (s *scope) removeTree(ctx context.Context, dir *node, name string, info fs.FileInfo, deleted *int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(dir.path, name)
	if closed := s.closes(dir, name, info); closed != nil {
		return s.refuse(path, closed)
	}
	if info.IsDir() {
		if err := s.empty(ctx, dir, name, info, deleted); err != nil {
			return err
		}
	}
	if err := dir.root.Remove(name); err != nil {
		return fmt.Errorf("%s: %w", path, cause(err))
	}
	*deleted++
	return nil
}

func (s *scope) empty(ctx context.Context, dir *node, name string, info fs.FileInfo, deleted *int) error {
	child, err := s.enter(dir, name, info)
	if err != nil {
		return err
	}
	defer func() { _ = child.root.Close() }()
	for {
		held, err := s.children(ctx, child, nameBatch)
		if err != nil {
			return fmt.Errorf("%s: %w", child.path, cause(err))
		}
		if len(held) == 0 {
			return nil
		}
		for _, name := range held {
			info, err := child.root.Lstat(name)
			if err != nil {
				return fmt.Errorf("%s: %w", filepath.Join(child.path, name), cause(err))
			}
			if err := s.removeTree(ctx, child, name, info, deleted); err != nil {
				return err
			}
		}
	}
}

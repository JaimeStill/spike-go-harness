package datadir

import (
	"context"
	"fmt"
	"os"
)

const mode = 0o700

// Dir is the lab's data directory, at Path.
type Dir struct {
	Path string
}

// Start creates the directory, and its missing parents, with mode 0700, and
// restricts one that exists to mode 0700, so only the lab's user reaches
// what the lab stores in it. It fails when Path names something other than
// a directory.
func (d *Dir) Start(context.Context) error {
	if err := os.MkdirAll(d.Path, mode); err != nil {
		return fmt.Errorf("datadir: creating %q: %w", d.Path, err)
	}
	if err := os.Chmod(d.Path, mode); err != nil {
		return fmt.Errorf("datadir: restricting %q: %w", d.Path, err)
	}
	return nil
}

package agent

import (
	"cmp"
	"context"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const mostScratchFiles = 100

type scratchFile struct {
	path     string
	modified time.Time
}

func (c *cycle) scratchFiles(ctx context.Context) (newest []string, more int) {
	var files []scratchFile
	count := 0
	_ = fs.WalkDir(c.scratch.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		count++
		if utf8.ValidString(path) && !strings.ContainsFunc(path, unicode.IsControl) {
			files = append(files, scratchFile{path, info.ModTime()})
		}
		return nil
	})
	slices.SortFunc(files, func(a, b scratchFile) int {
		return cmp.Or(b.modified.Compare(a.modified), cmp.Compare(a.path, b.path))
	})
	for _, f := range files[:min(len(files), mostScratchFiles)] {
		newest = append(newest, f.path)
	}
	return newest, count - len(newest)
}

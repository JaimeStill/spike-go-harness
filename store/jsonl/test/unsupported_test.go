//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd)

package jsonl_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

func TestUnsupported(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	if _, err := jsonl.Open(dir); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Open = %v, want ErrUnsupported", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after a refused Open, the directory's Stat = %v, want it missing", err)
	}
}

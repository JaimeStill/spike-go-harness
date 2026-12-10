//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package jsonl_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

func BenchmarkStreams(b *testing.B) {
	storetest.BenchStreams(b, func(b *testing.B) storetest.Backend {
		dir := b.TempDir()
		s := open(b, dir)
		return storetest.Backend{
			Streams: s.Streams(),
			Size:    func(context.Context) (int64, error) { return streamBytes(filepath.Join(dir, "streams")) },
		}
	})
}

func BenchmarkTornAppend(b *testing.B) {
	for _, turns := range []int{10, 100, 1000} {
		for _, torn := range []bool{false, true} {
			b.Run(fmt.Sprintf("turns=%d/torn=%t", turns, torn), func(b *testing.B) {
				dir := b.TempDir()
				streams := open(b, dir).Streams()
				input := storetest.SessionAppends(1)[1]
				var at store.Position
				var err error
				for _, records := range storetest.SessionAppends(turns) {
					if at, err = streams.Append(b.Context(), "session", at, records...); err != nil {
						b.Fatal(err)
					}
				}
				file := streamFile(dir, "session")
				for b.Loop() {
					if torn {
						b.StopTimer()
						tear(b, file)
						b.StartTimer()
					}
					if at, err = streams.Append(b.Context(), "session", at, input...); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func tear(b *testing.B, file string) {
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		b.Fatal(err)
	}
	_, err = f.WriteString(`{"records":[{"kind":"session/item","version":2,"payload":{"id":"01a2`)
	if err := errors.Join(err, f.Close()); err != nil {
		b.Fatal(err)
	}
}

func streamBytes(dir string) (int64, error) {
	var size int64
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	return size, err
}

package jsonl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/JaimeStill/spike-go-harness/store"
)

// ErrCorrupt is the error that a stream's file matches when a whole line of it isn't what an append
// wrote. A last line with no newline is an append that was cut short, and isn't corruption.
var ErrCorrupt = errors.New("jsonl: corrupt stream")

// Store is a directory of streams and blobs. Other Stores may have the same directory open, in this
// process and in others.
//
// The directory holds three others, whose directories have mode 0700 and files 0600. In a path, each
// segment of a name but the last is a directory ending in .d.
//
//   - streams holds one file for each stream: sessions/1 is streams/sessions.d/1.jsonl. Each append
//     is one line, {"records":[{"kind":K,"version":V,"payload":P},...],"position":N}, where N is the
//     stream's position after it.
//   - blobs holds one file for each blob: images/1.png is blobs/images.d/1.png.blob.
//   - tmp holds the blobs being put.
type Store struct {
	dir *directory
}

// Open opens the directory dir as a store, creating it and its parents, with mode 0700, when they are
// missing, and leaving the mode of one that exists. It also removes what puts cut short by a crash
// left behind. The caller closes the Store.
//
// On a system without flock, Windows included, Open creates nothing and fails with an error matching
// errors.ErrUnsupported.
func Open(dir string) (*Store, error) {
	if !lockSupported {
		return nil, fmt.Errorf("jsonl: opening %q: this system has no flock: %w", dir, errors.ErrUnsupported)
	}
	if err := makeDirectory(dir); err != nil {
		return nil, fmt.Errorf("jsonl: creating %q: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("jsonl: opening %q: %w", dir, err)
	}
	d := &directory{root: root, flush: (*os.File).Sync}
	if err := d.sweep(); err != nil {
		return nil, fmt.Errorf("jsonl: removing unfinished puts in %q: %w", dir, errors.Join(err, root.Close()))
	}
	return &Store{dir: d}, nil
}

// Streams returns the directory's streams.
//
// An Append is flushed to disk before it returns, and no read yields it sooner. When writing or
// flushing fails, Append takes the line back out and returns the error. If that fails too, or the
// process dies during the append, the records may be stored and read, though not flushed until the
// next append; a part of them is never read, and the next append removes it. An Append to a stream
// whose last line doesn't end in its position fails with an error matching ErrCorrupt, and checks no
// other line.
//
// A range over Read yields exactly the records stored when it starts, whatever is appended or
// deleted during it, and holds one append's records in memory at a time. It yields the records
// before a corrupt line, then an error matching ErrCorrupt.
//
// Append, Read, List, and Delete wait while another append to the stream is being flushed, until
// their context ends.
func (s *Store) Streams() store.Streams { return streams{s.dir} }

// Blobs returns the directory's blobs.
//
// A Put is flushed to disk before it returns. It fails when a blob is already under the key; of two
// puts of one key at the same time, both may succeed, and one whole blob stays. Neither ending the
// context, deleting the blob, nor closing the Store affects a blob once Open returns it.
func (s *Store) Blobs() store.Blobs { return blobs{s.dir} }

// Close closes the directory, for the streams and the blobs both. A method called afterwards fails
// with an error matching os.ErrClosed. Everything that succeeded is already on disk, so a process
// that exits without closing loses nothing.
func (s *Store) Close() error { return s.dir.root.Close() }

func makeDirectory(dir string) error {
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil
	}
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := makeDirectory(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, directoryMode); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	f, err := os.Open(parent)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

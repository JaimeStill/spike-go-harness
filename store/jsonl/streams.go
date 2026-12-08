package jsonl

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"strings"

	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	streamsTop   = "streams"
	streamSuffix = ".jsonl"
)

type streams struct{ *directory }

func (s streams) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	if err := store.ValidateName(stream); err != nil {
		return 0, err
	}
	line, err := encodeBatch(at, records)
	if err != nil {
		return 0, fmt.Errorf("jsonl: appending to %q: %w", stream, err)
	}
	if len(records) == 0 {
		line = nil
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	position, err := s.append(ctx, filePath(streamsTop, stream, streamSuffix), at, line)
	if err != nil {
		return 0, fmt.Errorf("jsonl: appending to %q: %w", stream, err)
	}
	if position != at {
		return 0, fmt.Errorf("%w: %q is at %d, not %d", store.ErrConflict, stream, position, at)
	}
	return at + store.Position(len(records)), nil
}

func (s streams) append(ctx context.Context, file string, at store.Position, line []byte) (store.Position, error) {
	create := at == 0 && len(line) > 0
	f, err := s.acquire(ctx, file, create)
	if !create && errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	end, size, err := wholeLines(f)
	if err != nil {
		return 0, err
	}
	position, err := positionAt(f, end)
	if err != nil || position != at || len(line) == 0 {
		return position, err
	}
	if size > end {
		if err := s.truncate(f, end); err != nil {
			return 0, err
		}
	}
	if end == 0 {
		if err := s.flushParents(file); err != nil {
			return 0, err
		}
	}
	_, err = f.WriteAt(line, end)
	if err == nil {
		err = s.flush(f)
	}
	if err != nil {
		return 0, errors.Join(err, s.truncate(f, end))
	}
	return position, nil
}

func (s streams) truncate(f *os.File, size int64) error {
	if err := f.Truncate(size); err != nil {
		return err
	}
	return s.flush(f)
}

func (s streams) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	return func(yield func(store.Stored, error) bool) {
		if err := store.ValidateName(stream); err != nil {
			yield(store.Stored{}, err)
			return
		}
		if err := ctx.Err(); err != nil {
			yield(store.Stored{}, err)
			return
		}
		f, end, err := s.snapshot(ctx, filePath(streamsTop, stream, streamSuffix))
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err != nil {
			yield(store.Stored{}, fmt.Errorf("jsonl: reading %q: %w", stream, err))
			return
		}
		defer func() { _ = f.Close() }()
		if position, err := positionAt(f, end); err == nil && after >= position {
			return
		}
		for b, err := range batches(f, end) {
			if err != nil {
				yield(store.Stored{}, fmt.Errorf("jsonl: reading %q: %w", stream, err))
				return
			}
			first := b.Position - store.Position(len(b.Records)) + 1
			for i, r := range b.Records {
				position := first + store.Position(i)
				if position <= after {
					continue
				}
				if err := ctx.Err(); err != nil {
					yield(store.Stored{}, err)
					return
				}
				if !yield(store.Stored{Record: store.Record(r), Position: position}, nil) {
					return
				}
			}
			if err := ctx.Err(); err != nil {
				yield(store.Stored{}, err)
				return
			}
		}
	}
}

func (s streams) snapshot(ctx context.Context, file string) (*os.File, int64, error) {
	f, err := s.root.Open(file)
	if err != nil {
		return nil, 0, err
	}
	if err := lock(ctx, f, false); err != nil {
		return nil, 0, errors.Join(err, f.Close())
	}
	end, _, err := wholeLines(f)
	if err := errors.Join(err, unlock(f)); err != nil {
		return nil, 0, errors.Join(err, f.Close())
	}
	return f, end, nil
}

func batches(f *os.File, end int64) iter.Seq2[batch, error] {
	return func(yield func(batch, error) bool) {
		reader := bufio.NewReaderSize(io.NewSectionReader(f, 0, end), scanSize)
		var at store.Position
		for start := int64(0); start < end; {
			line, err := reader.ReadBytes('\n')
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			if err != nil {
				yield(batch{}, err)
				return
			}
			b, err := decodeBatch(line, at)
			if err != nil {
				yield(batch{}, fmt.Errorf("%w: the line at byte %d: %w", ErrCorrupt, start, err))
				return
			}
			start += int64(len(line))
			at = b.Position
			if !yield(b, nil) {
				return
			}
		}
	}
}

func (s streams) List(ctx context.Context, prefix string) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		if err := ctx.Err(); err != nil {
			yield("", err)
			return
		}
		s.walk(ctx, streamsTop, "", prefix, yield)
	}
}

func (s streams) walk(ctx context.Context, dir, parent, prefix string, yield func(string, error) bool) bool {
	entries, err := s.entries(dir)
	if err != nil {
		yield("", fmt.Errorf("jsonl: listing: %w", err))
		return false
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			yield("", err)
			return false
		}
		if segment, ok := strings.CutSuffix(entry, directorySuffix); ok {
			under := parent + segment + "/"
			matches := strings.HasPrefix(under, prefix) || strings.HasPrefix(prefix, under)
			if matches && store.ValidateName(parent+segment) == nil && !s.walk(ctx, dir+"/"+entry, under, prefix, yield) {
				return false
			}
			continue
		}
		segment, ok := strings.CutSuffix(entry, streamSuffix)
		name := parent + segment
		if !ok || !strings.HasPrefix(name, prefix) || store.ValidateName(name) != nil {
			continue
		}
		exists, err := s.exists(ctx, dir+"/"+entry)
		if err != nil {
			yield("", fmt.Errorf("jsonl: listing %q: %w", name, err))
			return false
		}
		if exists && !yield(name, nil) {
			return false
		}
	}
	return true
}

func (s streams) exists(ctx context.Context, file string) (bool, error) {
	f, end, err := s.snapshot(ctx, file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return end > 0, f.Close()
}

func (s streams) Delete(ctx context.Context, stream string) error {
	if err := store.ValidateName(stream); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.delete(ctx, filePath(streamsTop, stream, streamSuffix)); err != nil {
		return fmt.Errorf("jsonl: deleting %q: %w", stream, err)
	}
	return nil
}

func (s streams) delete(ctx context.Context, file string) error {
	f, err := s.acquire(ctx, file, false)
	if err == nil {
		err = errors.Join(s.root.Remove(file), f.Close())
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.finishRemoval(ctx, file)
}

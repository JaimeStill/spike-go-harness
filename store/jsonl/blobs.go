package jsonl

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	blobsTop   = "blobs"
	blobSuffix = ".blob"
)

type blobs struct{ *directory }

func (b blobs) Put(ctx context.Context, key string, body io.Reader) error {
	if err := store.ValidateName(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.put(ctx, filePath(blobsTop, key, blobSuffix), body); err != nil {
		return fmt.Errorf("jsonl: putting blob %q: %w", key, err)
	}
	return nil
}

func (b blobs) put(ctx context.Context, file string, body io.Reader) error {
	if _, err := b.root.Lstat(file); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	temporary := temporaries + "/" + rand.Text()
	f, err := b.createTemporary(ctx, temporary)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(f, contextReader{ctx, body})
	if err == nil {
		err = b.flush(f)
	}
	if err == nil {
		err = b.place(ctx, file, func() error { return b.root.Rename(temporary, file) })
	}
	if err != nil {
		return errors.Join(err, b.root.Remove(temporary))
	}
	return b.flushParents(file)
}

func (b blobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := store.ValidateName(key); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := b.root.Open(filePath(blobsTop, key, blobSuffix))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: blob %q", store.ErrNotFound, key)
	}
	if err != nil {
		return nil, fmt.Errorf("jsonl: opening blob %q: %w", key, err)
	}
	return f, nil
}

func (b blobs) Delete(ctx context.Context, key string) error {
	if err := store.ValidateName(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	file := filePath(blobsTop, key, blobSuffix)
	err := b.root.Remove(file)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		err = b.finishRemoval(ctx, file)
	}
	if err != nil {
		return fmt.Errorf("jsonl: deleting blob %q: %w", key, err)
	}
	return nil
}

type contextReader struct {
	ctx  context.Context
	body io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.body.Read(p)
}

package blob

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/standards-lab/go-storage"
)

var _ store.Blobs = (*Blobs)(nil)

// Blobs is a store.Blobs over a go-storage client. Each blob is the object under its key, as the
// caller gives it. Every error the client returns passes through matchable, so one matching
// storage.ErrUnavailable or storage.ErrNotReady still does.
type Blobs struct {
	client storage.Client
}

// New returns the Blobs over client. Blobs never starts or shuts down client; the caller owns its
// lifecycle. New panics when client is nil.
func New(client storage.Client) *Blobs {
	if client == nil {
		panic("blob: New requires a client")
	}
	return &Blobs{client: client}
}

// Put stores the bytes of body under key, with no declared size and the default content type. A
// second Put of a key replaces the blob.
func (b *Blobs) Put(ctx context.Context, key string, body io.Reader) error {
	if err := ready(ctx, key); err != nil {
		return err
	}
	if _, err := b.client.Put(ctx, key, body, storage.PutOptions{}); err != nil {
		return fmt.Errorf("blob: putting %q: %w", key, err)
	}
	return nil
}

// Open returns the bytes of the blob under key. A missing blob's error matches storage.ErrNotFound
// as well as store.ErrNotFound.
func (b *Blobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ready(ctx, key); err != nil {
		return nil, err
	}
	got, err := b.client.Get(ctx, key, storage.GetOptions{})
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, fmt.Errorf("%w: blob %q: %w", store.ErrNotFound, key, err)
		}
		return nil, fmt.Errorf("blob: opening %q: %w", key, err)
	}
	return got.Body, nil
}

// Delete deletes the blob under key.
func (b *Blobs) Delete(ctx context.Context, key string) error {
	if err := ready(ctx, key); err != nil {
		return err
	}
	if err := b.client.Delete(ctx, key); err != nil {
		return fmt.Errorf("blob: deleting %q: %w", key, err)
	}
	return nil
}

func ready(ctx context.Context, key string) error {
	if err := store.ValidateName(key); err != nil {
		return err
	}
	return ctx.Err()
}

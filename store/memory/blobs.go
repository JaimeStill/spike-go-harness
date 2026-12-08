package memory

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/JaimeStill/spike-go-harness/store"
)

var _ store.Blobs = (*Blobs)(nil)

// Blobs is a store.Blobs in memory. Its zero value is empty and ready to use, and it must not be
// copied after its first use.
type Blobs struct {
	mu    sync.RWMutex
	blobs map[string][]byte
}

// Put stores the bytes of body under key. It fails when a blob is already there, so a caller that
// uses a key twice learns of it.
func (b *Blobs) Put(ctx context.Context, key string, body io.Reader) error {
	if err := store.ValidateName(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return fmt.Errorf("memory: reading the body of blob %q: %w", key, err)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := b.blobs[key]; ok {
		return fmt.Errorf("memory: blob %q is already stored", key)
	}
	if b.blobs == nil {
		b.blobs = map[string][]byte{}
	}
	b.blobs[key] = data
	return nil
}

// Open returns the bytes of the blob under key. Neither ending ctx nor deleting the blob affects
// them once it returns.
func (b *Blobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := store.ValidateName(key); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.RLock()
	data, ok := b.blobs[key]
	b.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: blob %q", store.ErrNotFound, key)
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// Delete deletes the blob under key.
func (b *Blobs) Delete(ctx context.Context, key string) error {
	if err := store.ValidateName(key); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(b.blobs, key)
	return nil
}

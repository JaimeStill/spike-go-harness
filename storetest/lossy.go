package storetest

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
)

// LossyBlobs is a store.Blobs that loses content, for a test of what its reader does when a blob is
// missing or can't be read. It must not be copied after its first use.
type LossyBlobs struct {
	// Blobs keeps what isn't lost. It is required.
	store.Blobs

	mu       sync.Mutex
	contents map[string]string
	opened   []string
	broken   error
}

// Put stores body in Blobs under key, unless its content starts with "lost". It then succeeds and
// stores nothing.
func (b *LossyBlobs) Put(ctx context.Context, key string, body io.Reader) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	content := string(data)
	b.mu.Lock()
	if b.contents == nil {
		b.contents = map[string]string{}
	}
	b.contents[key] = content
	b.mu.Unlock()
	if strings.HasPrefix(content, "lost") {
		return nil
	}
	return b.Blobs.Put(ctx, key, bytes.NewReader(data))
}

// Open opens the blob that Blobs holds under key, or returns the error given to Break.
func (b *LossyBlobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	b.mu.Lock()
	b.opened = append(b.opened, b.contents[key])
	broken := b.broken
	b.mu.Unlock()
	if broken != nil {
		return nil, broken
	}
	return b.Blobs.Open(ctx, key)
}

// Break makes each later Open fail with err, or work again when err is nil.
func (b *LossyBlobs) Break(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.broken = err
}

// Lose deletes every blob put with the content. It fails the test when there is none.
func (b *LossyBlobs) Lose(t *testing.T, content string) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	found := false
	for key, held := range b.contents {
		if held != content {
			continue
		}
		found = true
		if err := b.Delete(t.Context(), key); err != nil {
			t.Fatal(err)
		}
	}
	if !found {
		t.Fatalf("no blob was put with the content %q", content)
	}
}

// Opened returns the content put under each key opened since the last call of Opened, in order,
// those lost and those that failed included.
func (b *LossyBlobs) Opened() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	opened := b.opened
	b.opened = nil
	return opened
}

// Keys returns how many keys Put was given, those whose content is lost included.
func (b *LossyBlobs) Keys() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.contents)
}

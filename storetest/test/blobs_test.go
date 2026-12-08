package storetest_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

type blobs struct {
	put    func(ctx context.Context, key string, body io.Reader) error
	open   func(ctx context.Context, key string) (io.ReadCloser, error)
	delete deleteFunc
}

func (b *blobs) Put(ctx context.Context, key string, body io.Reader) error {
	return b.put(ctx, key, body)
}

func (b *blobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	return b.open(ctx, key)
}

func (b *blobs) Delete(ctx context.Context, key string) error {
	return b.delete(ctx, key)
}

func breakBlobs(change func(b *blobs, m *memory.Blobs)) func() store.Blobs {
	return func() store.Blobs {
		m := new(memory.Blobs)
		b := &blobs{put: m.Put, open: m.Open, delete: m.Delete}
		change(b, m)
		return b
	}
}

var brokenBlobs = []broken[store.Blobs]{
	{name: "stores what it read of a body that fails", failing: "BodyFails", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		b.put = func(ctx context.Context, key string, body io.Reader) error {
			data, err := io.ReadAll(body)
			return errors.Join(err, m.Put(ctx, key, bytes.NewReader(data)))
		}
	})},
	{name: "cuts a large blob", failing: "PutAndOpen", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		b.put = func(ctx context.Context, key string, body io.Reader) error {
			return m.Put(ctx, key, io.LimitReader(body, 1<<20))
		}
	})},
	{name: "opens a missing blob with an error of its own", failing: "Missing", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		b.open = func(ctx context.Context, key string) (io.ReadCloser, error) {
			body, err := m.Open(ctx, key)
			if err != nil {
				return nil, errors.New("no such file")
			}
			return body, nil
		}
	})},
	{name: "keeps the caller's bytes", failing: "OwnsBytes", backend: breakBlobs(func(b *blobs, _ *memory.Blobs) {
		kept := map[string][]byte{}
		b.put = func(_ context.Context, key string, body io.Reader) error {
			if buffer, ok := body.(*bytes.Buffer); ok {
				kept[key] = buffer.Bytes()
			}
			return nil
		}
		b.open = func(_ context.Context, key string) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(kept[key])), nil
		}
	})},
	{name: "shares one reader between opens", failing: "OpenTwice", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		var shared io.ReadCloser
		b.open = func(ctx context.Context, key string) (io.ReadCloser, error) {
			var err error
			if shared == nil {
				shared, err = m.Open(ctx, key)
			}
			return shared, err
		}
	})},
	{name: "opens any key", failing: "InvalidKey", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		b.open = func(ctx context.Context, key string) (io.ReadCloser, error) {
			if store.ValidateName(key) != nil {
				return nil, store.ErrNotFound
			}
			return m.Open(ctx, key)
		}
	})},
	{name: "fails to delete a missing blob", failing: "Delete", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		b.delete = func(ctx context.Context, key string) error {
			if _, err := m.Open(ctx, key); err != nil {
				return err
			}
			return m.Delete(ctx, key)
		}
	})},
	{name: "ignores the context", failing: "Canceled", backend: breakBlobs(func(b *blobs, m *memory.Blobs) {
		b.put = func(ctx context.Context, key string, body io.Reader) error {
			return m.Put(context.WithoutCancel(ctx), key, body)
		}
	})},
}

func TestRunBlobsCatches(t *testing.T) {
	catches(t, brokenBlobs, storetest.RunBlobs)
}

func TestRunBlobsShared(t *testing.T) {
	var mu sync.Mutex
	puts := map[string]int{}
	shared := new(memory.Blobs)
	recording := &blobs{open: shared.Open, delete: shared.Delete, put: func(ctx context.Context, key string, body io.Reader) error {
		err := shared.Put(ctx, key, body)
		if err == nil {
			mu.Lock()
			defer mu.Unlock()
			puts[key]++
		}
		return err
	}}
	storetest.RunBlobs(t, func(*testing.T) store.Blobs { return recording })
	if len(puts) == 0 {
		t.Error("the suite put no blob")
	}
	for key, n := range puts {
		if n != 1 {
			t.Errorf("the suite put %q %d times, want once", key, n)
		}
		if _, err := shared.Open(t.Context(), key); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("after the suite, Open(%q) = %v, want ErrNotFound", key, err)
		}
	}
}

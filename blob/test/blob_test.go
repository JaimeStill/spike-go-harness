package blob_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/blob"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/storetest"
	"github.com/standards-lab/go-storage"
	"github.com/standards-lab/go-storage/storagetest"
)

func TestBlobsOverFake(t *testing.T) {
	storetest.RunBlobs(t, func(*testing.T) store.Blobs {
		return blob.New(storagetest.NewFake(storagetest.Options{}))
	})
}

func TestBlobsOverStore(t *testing.T) {
	storetest.RunBlobs(t, func(t *testing.T) store.Blobs {
		return blob.New(started(t, storagetest.NewFake(storagetest.Options{})))
	})
}

func TestRefusedKeyReachesNoClient(t *testing.T) {
	blobs := blob.New(unreached{})
	for _, key := range []string{"", "Upper", "a//b", "../a", "a/"} {
		if err := blobs.Put(t.Context(), key, strings.NewReader("x")); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Put(%q) = %v, want ErrInvalidName", key, err)
		}
		if _, err := blobs.Open(t.Context(), key); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Open(%q) = %v, want ErrInvalidName", key, err)
		}
		if err := blobs.Delete(t.Context(), key); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Delete(%q) = %v, want ErrInvalidName", key, err)
		}
	}
}

func TestDoneContextReachesNoClient(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithTimeout(t.Context(), 0)
	defer stop()
	for _, c := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"canceled", canceled, context.Canceled},
		{"expired", expired, context.DeadlineExceeded},
	} {
		t.Run(c.name, func(t *testing.T) {
			blobs := blob.New(unreached{})
			if err := blobs.Put(c.ctx, "a", strings.NewReader("x")); !errors.Is(err, c.want) {
				t.Errorf("Put = %v, want %v", err, c.want)
			}
			if _, err := blobs.Open(c.ctx, "a"); !errors.Is(err, c.want) {
				t.Errorf("Open = %v, want %v", err, c.want)
			}
			if err := blobs.Delete(c.ctx, "a"); !errors.Is(err, c.want) {
				t.Errorf("Delete = %v, want %v", err, c.want)
			}
		})
	}
}

func TestKeyAsGiven(t *testing.T) {
	fake := storagetest.NewFake(storagetest.Options{})
	blobs := blob.New(fake)
	if err := blobs.Put(t.Context(), "sessions/a/b.txt", strings.NewReader("body")); err != nil {
		t.Fatal(err)
	}
	if _, err := fake.Stat(t.Context(), "sessions/a/b.txt"); err != nil {
		t.Fatalf("Stat of the key as given: %v", err)
	}
	if opts, read := fake.LastPut(); opts != (storage.PutOptions{}) || read != 4 {
		t.Errorf("LastPut = %+v after %d bytes, want no options after 4", opts, read)
	}
}

func TestPutReplaces(t *testing.T) {
	blobs := blob.New(storagetest.NewFake(storagetest.Options{}))
	for _, body := range []string{"one", "two"} {
		if err := blobs.Put(t.Context(), "a", strings.NewReader(body)); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, blobs, "a"); got != "two" {
		t.Errorf("Open after a second Put = %q, want %q", got, "two")
	}
}

func TestMissing(t *testing.T) {
	blobs := blob.New(storagetest.NewFake(storagetest.Options{}))
	_, err := blobs.Open(t.Context(), "missing")
	for _, want := range []error{store.ErrNotFound, storage.ErrNotFound, storagetest.ErrNoSuchKey} {
		if !errors.Is(err, want) {
			t.Errorf("Open of a missing blob = %v, want it to match %v", err, want)
		}
	}
}

func TestUnavailable(t *testing.T) {
	fake := storagetest.NewFake(storagetest.Options{})
	blobs := blob.New(fake)
	if err := blobs.Put(t.Context(), "a", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	fake.SetDown(true)
	if err := blobs.Put(t.Context(), "b", strings.NewReader("x")); !errors.Is(err, storage.ErrUnavailable) {
		t.Errorf("Put during an outage = %v, want ErrUnavailable", err)
	}
	_, err := blobs.Open(t.Context(), "a")
	if !errors.Is(err, storage.ErrUnavailable) || errors.Is(err, store.ErrNotFound) {
		t.Errorf("Open during an outage = %v, want ErrUnavailable and not ErrNotFound", err)
	}
	if err := blobs.Delete(t.Context(), "a"); !errors.Is(err, storage.ErrUnavailable) {
		t.Errorf("Delete during an outage = %v, want ErrUnavailable", err)
	}
}

func TestStoreNotStarted(t *testing.T) {
	blobs := blob.New(storage.New(storagetest.NewFake(storagetest.Options{}), finalized(t)))
	if err := blobs.Put(t.Context(), "a", strings.NewReader("x")); !errors.Is(err, storage.ErrNotReady) {
		t.Errorf("Put = %v, want ErrNotReady", err)
	}
	if _, err := blobs.Open(t.Context(), "a"); !errors.Is(err, storage.ErrNotReady) {
		t.Errorf("Open = %v, want ErrNotReady", err)
	}
	if err := blobs.Delete(t.Context(), "a"); !errors.Is(err, storage.ErrNotReady) {
		t.Errorf("Delete = %v, want ErrNotReady", err)
	}
}

func TestNewNil(t *testing.T) {
	defer func() {
		if got, want := recover(), "blob: New requires a client"; got != want {
			t.Errorf("New(nil) panicked with %v, want %q", got, want)
		}
	}()
	blob.New(nil)
}

type unreached struct {
	storage.Client
}

func finalized(t *testing.T) storage.Config {
	t.Helper()
	cfg := storage.Config{Container: "blobs"}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	return cfg
}

func started(t *testing.T, client storage.Client) *storage.Store {
	t.Helper()
	s := storage.New(client, finalized(t))
	if err := s.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	})
	return s
}

func read(t *testing.T, blobs store.Blobs, key string) string {
	t.Helper()
	body, err := blobs.Open(t.Context(), key)
	if err != nil {
		t.Fatalf("Open(%q): %v", key, err)
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("reading %q: %v", key, err)
	}
	return string(data)
}

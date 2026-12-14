package storetest_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

func TestLossyBlobs(t *testing.T) {
	storetest.RunBlobs(t, func(*testing.T) store.Blobs { return &storetest.LossyBlobs{Blobs: &memory.Blobs{}} })

	blobs := &storetest.LossyBlobs{Blobs: &memory.Blobs{}}
	for key, content := range map[string]string{"a": "kept", "b": "lost photo", "c": "photo"} {
		if err := blobs.Put(t.Context(), key, strings.NewReader(content)); err != nil {
			t.Fatal(err)
		}
	}
	opens := func(key, want string, fails error) {
		t.Helper()
		body, err := blobs.Open(t.Context(), key)
		if !errors.Is(err, fails) {
			t.Fatalf("opening %s = %v, want %v", key, err, fails)
		}
		if err != nil {
			return
		}
		got, err := io.ReadAll(body)
		if err := errors.Join(err, body.Close()); err != nil || string(got) != want {
			t.Errorf("%s holds %q, %v, want %q", key, got, err, want)
		}
	}
	opens("a", "kept", nil)
	opens("b", "", store.ErrNotFound)
	opens("c", "photo", nil)
	blobs.Lose(t, "photo")
	opens("c", "", store.ErrNotFound)
	if got, want := blobs.Opened(), []string{"kept", "lost photo", "photo", "photo"}; !slices.Equal(got, want) {
		t.Errorf("opened %q, want %q", got, want)
	}
	if got := blobs.Keys(); got != 3 {
		t.Errorf("%d keys were put, want 3", got)
	}
	down := errors.New("the store is down")
	blobs.Break(down)
	opens("a", "", down)
	blobs.Break(nil)
	opens("a", "kept", nil)
	if got, want := blobs.Opened(), []string{"kept", "kept"}; !slices.Equal(got, want) {
		t.Errorf("opened %q since, want %q", got, want)
	}
}

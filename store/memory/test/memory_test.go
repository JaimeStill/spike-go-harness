package memory_test

import (
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

func TestStreams(t *testing.T) {
	storetest.RunStreams(t, func(*testing.T) store.Streams { return new(memory.Streams) })
}

func TestBlobs(t *testing.T) {
	storetest.RunBlobs(t, func(*testing.T) store.Blobs { return new(memory.Blobs) })
}

func TestPutTwice(t *testing.T) {
	blobs := new(memory.Blobs)
	if err := blobs.Put(t.Context(), "a", strings.NewReader("one")); err != nil {
		t.Fatal(err)
	}
	if err := blobs.Put(t.Context(), "a", strings.NewReader("two")); err == nil {
		t.Error("a second Put under one key succeeded, want an error")
	}
}

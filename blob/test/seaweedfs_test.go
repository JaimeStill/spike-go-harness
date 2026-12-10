package blob_test

import (
	"os"
	"testing"

	"github.com/JaimeStill/spike-go-harness/blob"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/storetest"
	"github.com/standards-lab/go-storage"
	"github.com/standards-lab/go-storage/s3"
)

const endpointEnv = "SEAWEEDFS_ENDPOINT"

func TestBlobsOverSeaweedFS(t *testing.T) {
	endpoint := os.Getenv(endpointEnv)
	if endpoint == "" {
		t.Skipf("%s not set; mise run acceptance sets it", endpointEnv)
	}
	cfg := storage.Config{
		Endpoint:  endpoint,
		Container: "spike-go-harness-blobs",
		Account:   "admin",
		Key:       "secret",
	}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	client, err := s3.New(cfg)
	if err != nil {
		t.Fatalf("s3.New: %v", err)
	}
	if err := client.EnsureContainer(t.Context()); err != nil {
		t.Fatalf("EnsureContainer: %v", err)
	}
	storetest.RunBlobs(t, func(*testing.T) store.Blobs {
		return blob.New(client)
	})
}

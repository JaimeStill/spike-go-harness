package storetest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/JaimeStill/spike-go-harness/store"
)

const largeBlob = 3 << 20

// RunBlobs proves a store.Blobs, with one subtest for each behavior of the contract. It calls
// newBlobs once for each subtest, and every call may return the same backend.
//
// Every blob it puts is under a random key of its own, used once, and is deleted when its subtest
// ends, so the backend may be shared and may hold other blobs. The largest is 3 MiB.
func RunBlobs(t *testing.T, newBlobs func(t *testing.T) store.Blobs) {
	t.Helper()
	for _, c := range blobCases {
		t.Run(c.name, func(t *testing.T) {
			c.check(&blobSuite{T: t, Blobs: newBlobs(t), prefix: newPrefix()})
		})
	}
}

var blobCases = []struct {
	name  string
	check func(s *blobSuite)
}{
	{"PutAndOpen", checkPutAndOpen},
	{"Missing", checkMissing},
	{"BodyFails", checkBodyFails},
	{"OwnsBytes", checkBlobOwnsBytes},
	{"OpenTwice", checkOpenTwice},
	{"InvalidKey", checkInvalidKey},
	{"LongKey", checkLongKey},
	{"Delete", checkBlobDelete},
	{"Canceled", checkBlobCanceled},
	{"Concurrent", checkBlobsConcurrent},
}

type blobSuite struct {
	*testing.T
	store.Blobs
	prefix string
}

func (s *blobSuite) key(name string) string {
	key := s.prefix + name
	s.Cleanup(func() {
		within(s.T, fmt.Sprintf("deleting %q at the end", key), func(ctx context.Context) error {
			return s.Delete(ctx, key)
		})
	})
	return key
}

func (s *blobSuite) put(key string, body io.Reader) {
	s.Helper()
	if err := s.Put(s.Context(), key, body); err != nil {
		s.Fatalf("Put(%q): %v", key, err)
	}
}

func (s *blobSuite) holds(key string, want []byte) {
	s.Helper()
	got, err := load(s.Context(), s.Blobs, key)
	if err != nil {
		s.Errorf("Open(%q): %v", key, err)
	} else if !bytes.Equal(got, want) {
		s.Errorf("Open(%q) has %d bytes that aren't the %d bytes put", key, len(got), len(want))
	}
}

func (s *blobSuite) lacks(key string) {
	s.Helper()
	_, err := load(s.Context(), s.Blobs, key)
	s.fails(fmt.Sprintf("Open(%q) of a missing blob", key), err, store.ErrNotFound)
}

func (s *blobSuite) fails(what string, err, want error) {
	s.Helper()
	if !errors.Is(err, want) {
		s.Errorf("%s = %v, want an error matching %q", what, err, want)
	}
}

func load(ctx context.Context, blobs store.Blobs, key string) ([]byte, error) {
	body, err := blobs.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(body)
	return data, errors.Join(err, body.Close())
}

func randomBytes(size int) []byte {
	data := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{}).Read(data)
	return data
}

func checkPutAndOpen(s *blobSuite) {
	large := randomBytes(largeBlob)
	for _, c := range []struct {
		name string
		data []byte
		body io.Reader
	}{
		{"text.txt", []byte("text"), strings.NewReader("text")},
		{"empty", nil, strings.NewReader("")},
		{"binary", large[:1000], bytes.NewReader(large[:1000])},
		{"one-byte-reads", large[:1000], iotest.OneByteReader(bytes.NewReader(large[:1000]))},
		{"data-with-eof", large[:1000], iotest.DataErrReader(bytes.NewReader(large[:1000]))},
		{"large", large, struct{ io.Reader }{bytes.NewReader(large)}},
	} {
		key := s.key(c.name)
		s.put(key, c.body)
		s.holds(key, c.data)
	}
}

func checkMissing(s *blobSuite) {
	s.put(s.key("a/b"), strings.NewReader("b"))
	for _, name := range []string{"a", "a/b/c", "a/c", "missing"} {
		s.lacks(s.prefix + name)
	}
}

func checkBodyFails(s *blobSuite) {
	for _, size := range []int{0, 10, largeBlob} {
		key := s.key(fmt.Sprint(size))
		body := io.MultiReader(bytes.NewReader(randomBytes(size)), iotest.ErrReader(errors.New("storetest: the body failed")))
		if err := s.Put(s.Context(), key, body); err == nil {
			s.Errorf("Put of a body that fails after %d bytes succeeded, want an error", size)
		}
		s.lacks(key)
	}
}

func checkBlobOwnsBytes(s *blobSuite) {
	key := s.key("a")
	data := []byte("as it was put")
	s.put(key, bytes.NewBuffer(data))
	clear(data)
	s.holds(key, []byte("as it was put"))
}

func checkOpenTwice(s *blobSuite) {
	key := s.key("a")
	data := randomBytes(100_000)
	s.put(key, bytes.NewReader(data))
	first, err := s.Open(s.Context(), key)
	if err != nil {
		s.Fatalf("Open: %v", err)
	}
	head := make([]byte, 10)
	if _, err := io.ReadFull(first, head); err != nil {
		s.Errorf("reading the first 10 bytes: %v", err)
	}
	s.holds(key, data)
	rest, err := io.ReadAll(first)
	if err != nil {
		s.Errorf("reading the rest: %v", err)
	}
	if !bytes.Equal(append(head, rest...), data) {
		s.Error("a blob opened and read while another read was open has other bytes than those put")
	}
	if err := first.Close(); err != nil {
		s.Errorf("Close: %v", err)
	}

	unread, err := s.Open(s.Context(), key)
	if err != nil {
		s.Fatalf("Open: %v", err)
	}
	if err := unread.Close(); err != nil {
		s.Errorf("Close before reading: %v", err)
	}
	s.holds(key, data)
}

func checkInvalidKey(s *blobSuite) {
	for _, key := range invalidNames(s.prefix) {
		err := s.Put(s.Context(), key, strings.NewReader("x"))
		s.fails(fmt.Sprintf("Put to %q", key), err, store.ErrInvalidName)
		if err == nil {
			_ = s.Delete(s.Context(), key)
			continue
		}
		_, err = load(s.Context(), s.Blobs, key)
		s.fails(fmt.Sprintf("Open of %q", key), err, store.ErrInvalidName)
		s.fails(fmt.Sprintf("Delete of %q", key), s.Delete(s.Context(), key), store.ErrInvalidName)
	}
}

func checkLongKey(s *blobSuite) {
	segment := s.key(strings.Repeat("a", store.MaxSegment))
	longest := s.key(strings.TrimPrefix(padded(s.prefix, store.MaxName), s.prefix))
	s.put(segment, strings.NewReader("segment"))
	s.put(longest, strings.NewReader("longest"))
	s.holds(segment, []byte("segment"))
	s.holds(longest, []byte("longest"))
}

func checkBlobDelete(s *blobSuite) {
	kept := []string{s.key("a"), s.key("a/b/c"), s.key("a/b2")}
	deleted := s.key("a/b")
	for _, key := range append(kept, deleted) {
		s.put(key, strings.NewReader(key))
	}
	for range 2 {
		if err := s.Delete(s.Context(), deleted); err != nil {
			s.Fatalf("Delete: %v", err)
		}
		s.lacks(deleted)
		for _, key := range kept {
			s.holds(key, []byte(key))
		}
	}
	if err := s.Delete(s.Context(), s.prefix+"missing/blob"); err != nil {
		s.Errorf("Delete of a blob never put: %v", err)
	}
}

func checkBlobCanceled(s *blobSuite) {
	held, missing := s.key("a"), s.key("b")
	s.put(held, strings.NewReader("held"))
	ctx, cancel := context.WithCancel(s.Context())
	cancel()
	s.fails("Put with a canceled context", s.Put(ctx, missing, strings.NewReader("x")), context.Canceled)
	for _, key := range []string{held, missing} {
		_, err := load(ctx, s.Blobs, key)
		s.fails(fmt.Sprintf("Open(%q) with a canceled context", key), err, context.Canceled)
		s.fails(fmt.Sprintf("Delete(%q) with a canceled context", key), s.Delete(ctx, key), context.Canceled)
	}
	s.holds(held, []byte("held"))
	s.lacks(missing)
}

func checkBlobsConcurrent(s *blobSuite) {
	const writers = 16
	keys := make([]string, writers)
	for w := range keys {
		keys[w] = s.key(fmt.Sprintf("dir/%d", w))
	}
	within(s.T, "concurrent puts, opens, and deletes", func(ctx context.Context) error {
		errs := make(chan error, writers)
		for _, key := range keys {
			go func() { errs <- useBlob(ctx, s.Blobs, key) }()
		}
		var failed []error
		for range keys {
			failed = append(failed, <-errs)
		}
		return errors.Join(failed...)
	})
}

func useBlob(ctx context.Context, blobs store.Blobs, key string) error {
	want := strings.Repeat(key, 1000)
	if err := blobs.Put(ctx, key, strings.NewReader(want)); err != nil {
		return fmt.Errorf("putting %q: %w", key, err)
	}
	got, err := load(ctx, blobs, key)
	if err != nil {
		return fmt.Errorf("opening %q: %w", key, err)
	}
	if string(got) != want {
		return fmt.Errorf("%q has other bytes than those put", key)
	}
	if err := blobs.Delete(ctx, key); err != nil {
		return fmt.Errorf("deleting %q: %w", key, err)
	}
	if _, err := load(ctx, blobs, key); !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("opening %q after its delete returned %v, want ErrNotFound", key, err)
	}
	return nil
}

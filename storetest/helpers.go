package storetest

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/store"
)

const stallLimit = 30 * time.Second

func newPrefix() string {
	return "storetest/" + strings.ToLower(rand.Text()) + "/"
}

func within(t *testing.T, what string, call func(ctx context.Context) error) {
	t.Helper()
	limit := stallLimit
	if deadline, ok := t.Deadline(); ok {
		limit = min(limit, time.Until(deadline)/2)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), limit)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- call(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	case <-ctx.Done():
		t.Errorf("%s: still blocked after %v", what, limit)
	}
}

func padded(prefix string, length int) string {
	name := prefix
	for length-len(name) > store.MaxSegment {
		size := min(store.MaxSegment, length-len(name)-2)
		name += strings.Repeat("a", size) + "/"
	}
	return name + strings.Repeat("a", length-len(name))
}

func invalidNames(prefix string) []string {
	return []string{
		"",
		"/" + prefix + "a",
		prefix,
		prefix + "a//b",
		prefix + "./a",
		prefix + "../a",
		prefix + "a/../b",
		prefix + ".a",
		prefix + "a.",
		prefix + "A",
		prefix + "a b",
		prefix + `a\b`,
		prefix + "a%2fb",
		prefix + "a\x00b",
		prefix + "é",
		prefix + strings.Repeat("a", store.MaxSegment+1),
		padded(prefix, store.MaxName+1),
	}
}

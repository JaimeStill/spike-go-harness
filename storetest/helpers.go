package storetest

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/store"
)

const stallLimit = 30 * time.Second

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

type suite struct {
	*testing.T
	prefix string
}

func newSuite(t *testing.T) suite {
	return suite{T: t, prefix: "storetest/" + strings.ToLower(rand.Text()) + "/"}
}

func (s suite) fails(what string, err, want error) {
	s.Helper()
	if !errors.Is(err, want) {
		s.Errorf("%s = %v, want an error matching %q", what, err, want)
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

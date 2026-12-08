package store

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// MaxName is the most bytes a stream's name or a blob's key has. Thirteen UUIDs joined by slashes
	// fit.
	MaxName = 512
	// MaxSegment is the most bytes one segment of a name has.
	MaxSegment = 128
)

// ErrInvalidName is the error that a stream name or blob key ValidateName refuses matches.
var ErrInvalidName = errors.New("store: invalid name")

// ValidateName returns an error matching ErrInvalidName unless name can name a stream or a blob.
// Every backend applies this rule and no other, to each stream name and blob key it is given.
//
// A name is one or more segments joined by slashes, such as sessions/0198c5f2, of at most MaxName
// bytes. A segment is 1 to MaxSegment bytes of lowercase ASCII letters, digits, '-', '_', and '.',
// and starts and ends with a letter or a digit. So no segment is empty, ".", or "..", no two names
// differ only in case, and a backend can keep files of its own beside its data under names that
// start with a dot.
func ValidateName(name string) error {
	if len(name) > MaxName {
		return fmt.Errorf("%w: %d bytes, over the limit of %d", ErrInvalidName, len(name), MaxName)
	}
	for segment := range strings.SplitSeq(name, "/") {
		if err := validateSegment(segment); err != nil {
			return fmt.Errorf("%w %q: %w", ErrInvalidName, name, err)
		}
	}
	return nil
}

func validateSegment(segment string) error {
	if segment == "" {
		return errors.New("a segment is empty")
	}
	if len(segment) > MaxSegment {
		return fmt.Errorf("a segment is %d bytes, over the limit of %d", len(segment), MaxSegment)
	}
	for i := range len(segment) {
		if c := segment[i]; !alphanumeric(c) && c != '-' && c != '_' && c != '.' {
			return fmt.Errorf("segment %q has %q; want lowercase letters, digits, '-', '_', and '.'", segment, c)
		}
	}
	if !alphanumeric(segment[0]) || !alphanumeric(segment[len(segment)-1]) {
		return fmt.Errorf("segment %q doesn't start and end with a letter or a digit", segment)
	}
	return nil
}

func alphanumeric(c byte) bool {
	return 'a' <= c && c <= 'z' || '0' <= c && c <= '9'
}

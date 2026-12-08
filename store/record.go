package store

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
)

// ErrInvalidRecord is the error that a record Record.Validate refuses matches.
var ErrInvalidRecord = errors.New("store: invalid record")

// Record is what a stream holds. A stored record is never rewritten: the layer that owns its kind
// upgrades an older version when it reads one, and refuses a kind it doesn't know or a version newer
// than its own. A store reads none of this, and returns every kind and version as it was appended.
type Record struct {
	// Kind names what the payload is, under ValidateName's rule.
	Kind string
	// Version is the version of the kind's schema that the payload follows, from 1.
	Version int
	// Payload is one JSON value. It reads back as an equal value: the same strings, any character
	// included, numbers equal in value at any precision, the same array elements in order, and the
	// same object members. Its bytes may differ, in whitespace, in the order of an object's members,
	// and in how a string or a number is spelled, so a layer that needs exact bytes stores them in a
	// JSON string.
	Payload jsontext.Value
}

// Validate returns an error matching ErrInvalidRecord unless a stream can hold r: its kind passes
// ValidateName, its version is at least 1, and its payload is one valid JSON value, in UTF-8 and
// with no object member named twice. Every backend applies this rule and no other to what it
// appends.
func (r Record) Validate() error {
	if err := ValidateName(r.Kind); err != nil {
		return fmt.Errorf("%w: kind: %v", ErrInvalidRecord, err)
	}
	if r.Version < 1 {
		return fmt.Errorf("%w: kind %q has version %d; want at least 1", ErrInvalidRecord, r.Kind, r.Version)
	}
	if !r.Payload.IsValid() {
		return fmt.Errorf("%w: kind %q has a payload that isn't one valid JSON value", ErrInvalidRecord, r.Kind)
	}
	return nil
}

// Stored is a record read from a stream.
type Stored struct {
	Record
	// Position is the stream's position just after the record, so 1 for the first. A read after it
	// starts at the next record.
	Position Position
}

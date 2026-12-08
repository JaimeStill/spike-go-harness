package store_test

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
)

const uuid = "0198c5f2-7d1e-7c3a-9b1f-2f6a54c0e8d7"

func TestValidateName(t *testing.T) {
	segment := strings.Repeat("a", store.MaxSegment)
	longest := strings.Repeat(segment+"/", 3) + strings.Repeat("a", store.MaxName-3*(store.MaxSegment+1))
	cases := map[string]struct {
		name  string
		valid bool
	}{
		"one segment":         {"rules", true},
		"one byte":            {"a", true},
		"a path":              {"sessions/" + uuid, true},
		"nested UUIDs":        {"sessions" + strings.Repeat("/"+uuid, 10), true},
		"every mark":          {"a-b_c.d/0.9", true},
		"dots inside":         {"a..b", true},
		"the longest segment": {segment, true},
		"the longest name":    {longest, true},
		"empty":               {"", false},
		"a slash":             {"/", false},
		"a leading slash":     {"/a", false},
		"a trailing slash":    {"a/", false},
		"an empty segment":    {"a//b", false},
		"dot":                 {".", false},
		"dot dot":             {"..", false},
		"a dot segment":       {"a/./b", false},
		"a dot dot segment":   {"a/../b", false},
		"a leading dot":       {"a/.b", false},
		"a trailing dot":      {"a./b", false},
		"a leading hyphen":    {"-a", false},
		"a trailing mark":     {"a_", false},
		"uppercase":           {"Rules", false},
		"a space":             {"a b", false},
		"a backslash":         {`a\b`, false},
		"a colon":             {"c:a", false},
		"a percent sign":      {"a%2fb", false},
		"NUL":                 {"a\x00b", false},
		"a newline":           {"a\nb", false},
		"beyond ASCII":        {"aéb", false},
		"invalid UTF-8":       {"a\xffb", false},
		"a segment too long":  {segment + "a", false},
		"a name too long":     {longest + "a", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := store.ValidateName(c.name)
			if c.valid && err != nil {
				t.Errorf("ValidateName(%q) = %v, want nil", c.name, err)
			}
			if !c.valid && !errors.Is(err, store.ErrInvalidName) {
				t.Errorf("ValidateName(%q) = %v, want ErrInvalidName", c.name, err)
			}
		})
	}
}

func TestRecordValidate(t *testing.T) {
	cases := map[string]struct {
		kind    string
		version int
		payload string
		valid   bool
	}{
		"an object":          {"item", 1, `{"a": [1, null]}`, true},
		"null":               {"item", 7, `null`, true},
		"a NUL character":    {"item", 1, `"\u0000"`, true},
		"no kind":            {"", 1, `{}`, false},
		"a kind not a name":  {"An Item", 1, `{}`, false},
		"no version":         {"item", 0, `{}`, false},
		"a negative version": {"item", -1, `{}`, false},
		"no payload":         {"item", 1, ``, false},
		"cut JSON":           {"item", 1, `{"a":`, false},
		"two values":         {"item", 1, `{} {}`, false},
		"a member twice":     {"item", 1, `{"a":1,"a":2}`, false},
		"invalid UTF-8":      {"item", 1, "\"\xff\"", false},
		"half a surrogate":   {"item", 1, `"\ud800"`, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := store.Record{Kind: c.kind, Version: c.version, Payload: jsontext.Value(c.payload)}.Validate()
			if c.valid && err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
			if !c.valid && !errors.Is(err, store.ErrInvalidRecord) {
				t.Errorf("Validate() = %v, want ErrInvalidRecord", err)
			}
		})
	}
}

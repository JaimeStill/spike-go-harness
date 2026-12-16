package slides_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/documents/slides"
)

const pixel = "data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA="

var content = regexp.MustCompile(`(?s)<section aria-label="(Slide \d+ of \d+)">\n<div class="content">\n(.*?)</div>\n<p class="number"`)

func show(t *testing.T, deck string) string {
	t.Helper()
	page, err := slides.Type().Show([]byte(deck))
	if err != nil {
		t.Fatalf("Show(%.60q) = %v", deck, err)
	}
	return string(page)
}

func drawn(t *testing.T, deck string) []string {
	t.Helper()
	var parts []string
	for _, match := range content.FindAllStringSubmatch(show(t, deck), -1) {
		parts = append(parts, strings.TrimSpace(match[2]))
	}
	return parts
}

func refused(t *testing.T, deck, says string) {
	t.Helper()
	s := slides.Type()
	note, err := s.Check([]byte(deck))
	if err == nil || note != "" || !strings.Contains(err.Error(), says) {
		t.Errorf("Check(%.60q) = %q, %v, want an error saying %q", deck, note, err, says)
	}
	page, shown := s.Show([]byte(deck))
	if shown == nil || page != nil || err != nil && shown.Error() != err.Error() {
		t.Errorf("Show(%.60q) = %d bytes, %v, want Check's error, %v", deck, len(page), shown, err)
	}
}

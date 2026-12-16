package slides

import (
	"bytes"
	"regexp"
)

var (
	setting     = regexp.MustCompile(`^["']?[\w$][\w$.-]*["']?[ \t]*:([ \t]|$)`)
	settingLine = regexp.MustCompile(`^([ \t]|#|-[ \t]|-?$)`)
)

func withoutSettings(deck []byte) []byte {
	first, rest, _ := bytes.Cut(deck, []byte("\n"))
	if !fence(first) {
		return deck
	}
	settings := false
	for start := true; len(rest) > 0; start = false {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte("\n"))
		switch {
		case start && len(bytes.TrimSpace(line)) == 0:
			return deck
		case fence(line):
			if settings {
				return rest
			}
			return deck
		case setting.Match(line):
			settings = true
		case !settingLine.Match(line):
			return deck
		}
	}
	return deck
}

func fence(line []byte) bool { return string(bytes.TrimRight(line, " \t")) == "---" }

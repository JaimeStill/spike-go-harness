package integration_test

import (
	"strings"
	"testing"
	"unicode"
)

func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToUpper(strings.ReplaceAll(text, "’", "'")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}

func wordErrors(got, want []string) int {
	row := make([]int, len(want)+1)
	for j := range row {
		row[j] = j
	}
	for i, g := range got {
		diagonal := row[0]
		row[0] = i + 1
		for j, w := range want {
			substituted := diagonal
			if g != w {
				substituted++
			}
			diagonal = row[j+1]
			row[j+1] = min(substituted, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(want)]
}

func digitsOf(text string) string {
	names := map[string]string{
		"ZERO": "0", "ONE": "1", "TWO": "2", "THREE": "3", "FOUR": "4",
		"FIVE": "5", "SIX": "6", "SEVEN": "7", "EIGHT": "8", "NINE": "9",
	}
	var b strings.Builder
	for _, word := range wordsOf(text) {
		if digit, ok := names[word]; ok {
			word = digit
		}
		for _, r := range word {
			if unicode.IsDigit(r) {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func TestWordErrors(t *testing.T) {
	const passage = "He walked the floor. He sat down."
	for name, tc := range map[string]struct {
		got, want string
		errors    int
	}{
		"the same in another case":      {"HE WALKED THE FLOOR HE SAT DOWN", passage, 0},
		"a curly apostrophe":            {"his wife’s action", "HIS WIFE'S ACTION", 0},
		"a word substituted":            {"He walked the door. He sat down.", passage, 1},
		"a word dropped":                {"He walked floor. He sat down.", passage, 1},
		"a word added":                  {"He walked the the floor. He sat down.", passage, 1},
		"a repeated passage given once": {passage, passage + " " + passage, 7},
		"a passage given twice":         {passage + " " + passage, passage, 7},
		"nothing":                       {"", passage, 7},
	} {
		t.Run(name, func(t *testing.T) {
			if got := wordErrors(wordsOf(tc.got), wordsOf(tc.want)); got != tc.errors {
				t.Errorf("%d words are wrong, want %d", got, tc.errors)
			}
		})
	}
}

func TestDigitsOf(t *testing.T) {
	for text, want := range map[string]string{
		"The access code is 7429.":                "7429",
		"It's **7-4-2-9**.":                       "7429",
		"The code is seven four two nine.":        "7429",
		"The code is seven four nine two.":        "7492",
		"I can't hear the clip, so I don't know.": "",
	} {
		if got := digitsOf(text); got != want {
			t.Errorf("digitsOf(%q) = %q, want %q", text, got, want)
		}
	}
}

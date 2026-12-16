package markdown

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
)

const (
	mostNamed = 5
	mostShown = 120
)

// ImageNote returns the note of a check on the images that won't show, from their addresses, or nothing for none.
// It names them as List does.
func ImageNote(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	these := "these images"
	if len(missing) == 1 {
		these = "this image"
	}
	return fmt.Sprintf("Expect %s not to show when the file is opened: %s. "+
		"Put each image inside the file, as a data: URL of an image type, and save it again.", these, List(missing))
}

// List names the first five of what a file holds, each as Quote does, and counts the rest.
func List(texts []string) string {
	named := make([]string, 0, mostNamed)
	for _, text := range texts[:min(len(texts), mostNamed)] {
		named = append(named, Quote(text))
	}
	list := strings.Join(named, ", ")
	if left := len(texts) - len(named); left > 0 {
		list += fmt.Sprintf(", and %d more", left)
	}
	return list
}

// Quote returns a text from a file quoted on one line, as Go quotes a string, and cut when it is over 120 bytes.
func Quote(text string) string {
	if len(text) > mostShown {
		text = string(filetext.WholeEnd([]byte(text[:mostShown]))) + "…"
	}
	return strconv.Quote(text)
}

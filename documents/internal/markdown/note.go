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
// It names the first five, quoted on one line and each cut when long, and counts the rest.
func ImageNote(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	these, more := "these images", ""
	if len(missing) == 1 {
		these = "this image"
	}
	named := make([]string, 0, mostNamed)
	for _, address := range missing[:min(len(missing), mostNamed)] {
		if len(address) > mostShown {
			address = string(filetext.WholeEnd([]byte(address[:mostShown]))) + "…"
		}
		named = append(named, strconv.Quote(address))
	}
	if left := len(missing) - len(named); left > 0 {
		more = fmt.Sprintf(", and %d more", left)
	}
	return fmt.Sprintf("Expect %s not to show when the file is opened: %s%s. "+
		"Put each image inside the file, as a data: URL of an image type, and save it again.", these, strings.Join(named, ", "), more)
}

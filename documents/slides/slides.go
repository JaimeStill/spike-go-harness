package slides

import (
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/internal/look"
	"github.com/JaimeStill/spike-go-harness/documents/internal/markdown"
	"github.com/JaimeStill/spike-go-harness/documents/palette"
)

const (
	mostBytes  = 500_000
	mostSlides = 500
)

// Type returns the type of a slide deck, text/markdown; variant=slides.
//
// # The deck
//
// A deck is CommonMark with GitHub's tables, strikethrough, task lists, and bare links. A line of three or more
// dashes starts the next slide wherever CommonMark reads it as a thematic break outside any list or quote: not in
// a code block, and not right under a line of text, which it makes a heading. A line of asterisks or underscores
// is a rule within its slide. A slide may be empty.
//
// Settings at the head aren't shown. They are the lines between a first line of --- and the next, when they start
// right under the first, hold at least one "key: value", and are otherwise comments, list items, and indented or
// blank lines. A deck that starts with any other --- starts with an empty slide.
//
// # The check
//
// Check refuses a deck with nothing to show, of over 500 kB, or that isn't UTF-8. It also refuses one that would
// take too long to draw: over 500 slides, a page of over 5 MB, or Markdown that nests too deep or crowds too much
// into one paragraph or table. Its note names the images that won't show, which are all but those of a data: URL
// of an image type. It doesn't decode the images.
//
// # The page
//
// Show refuses what Check refuses. Its page holds the slides one under another, each growing to hold its content
// and labelled with its place, such as Slide 2 of 7. Its text is in the palette's
// text color, its rules are gray, and its links are blue. The page follows the system's light or dark. It has no
// script and loads nothing, and its own Content-Security-Policy allows only its style and data: images. HTML in the
// deck shows as text, except that comments, which hold presenter notes, aren't shown. Only http:, https:, and
// mailto: links can be followed.
//
// # The palette
//
// The argument colors is the page's palette, whose zero value is the default. Type fails on one that isn't as
// palette.Colors describes it, naming the color.
func Type(colors palette.Colors) (artifact.Type, error) {
	page, err := look.New("slides", markup, colors)
	if err != nil {
		return artifact.Type{}, fmt.Errorf("slides: %w", err)
	}
	return artifact.Type{
		Media:  "text/markdown; variant=slides",
		Suffix: ".slides.md",
		Create: "A slide deck in Markdown, with a name that ends in .slides.md. Between two slides put a line of just ---, " +
			"with a blank line above and below it, and keep each slide short. Put images in the file as data: URLs, " +
			"since a viewer loads nothing from outside it, and write no HTML, which shows as text.",
		Check: check,
		Show:  func(data []byte) ([]byte, error) { return show(page, data) },
	}, nil
}

func check(data []byte) (string, error) {
	drawing, err := draw(data)
	if err != nil {
		return "", err
	}
	return markdown.ImageNote(drawing.Missing), nil
}

func draw(data []byte) (markdown.Drawing, error) {
	if len(data) > mostBytes {
		return markdown.Drawing{}, fmt.Errorf("the deck is %d bytes, more than the %d (500 kB) a deck may be; "+
			"use smaller images, or split it into two decks", len(data), mostBytes)
	}
	if !utf8.Valid(data) {
		return markdown.Drawing{}, errors.New("the deck isn't valid UTF-8 text; write it as UTF-8")
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	drawing, err := markdown.Split(withoutSettings(data))
	if err != nil {
		return markdown.Drawing{}, err
	}
	if drawing.Blank {
		return markdown.Drawing{}, errors.New("the deck has no content; write at least one slide")
	}
	if len(drawing.Parts) > mostSlides {
		return markdown.Drawing{}, fmt.Errorf("the deck has %d slides, more than the %d a deck may have; split it into more decks",
			len(drawing.Parts), mostSlides)
	}
	return drawing, nil
}

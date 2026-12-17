package palette

// Colors are a page's 16 colors. One that is left out takes its default, which is web-foundation's GitHub palette,
// so the zero value is that palette.
//
// A document's type mixes its tints, lines, and text from these in CSS, darker in light and lighter in dark, so
// that text and lines stay readable. A reader's theme, where a viewer adds one to the page, wins over them.
type Colors struct {
	// Bg is the page's background.
	Bg Color
	// Bg1 is the background of a block of code and of a table's head, one step from Bg toward the text.
	Bg1 Color
	// Bg2 is one more step toward the text. Code within a line is on an even mix of it and Bg1.
	Bg2 Color
	// Border is a quiet rule.
	Border Color
	// Border2 is a stronger rule: a table's lines, a thematic break, and a slide's edge.
	Border2 Color
	// Fg is the text.
	Fg Color
	// Fg2 is quieter text.
	Fg2 Color
	// Fg3 is the quietest text, and the border of a node with no color.
	Fg3 Color
	// Red is a whiteboard's color "1".
	Red Color
	// Orange is a whiteboard's color "2".
	Orange Color
	// Yellow is a whiteboard's color "3".
	Yellow Color
	// Green is a whiteboard's color "4".
	Green Color
	// Cyan is a whiteboard's color "5".
	Cyan Color
	// Blue is the color of links.
	Blue Color
	// Purple is a whiteboard's color "6".
	Purple Color
	// Magenta is the last of the hues.
	Magenta Color
}

// Color is one color as it is in light and in dark, each written as #rrggbb, in either case. The zero value takes
// the default. One with only its light or its dark is an error where a type is made.
type Color struct{ Light, Dark string }

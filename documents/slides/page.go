package slides

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"

	"github.com/JaimeStill/spike-go-harness/documents/internal/look"
)

//go:embed deck.html.tmpl
var markup string

var page = look.New("slides", markup)

type deck struct {
	Title  string
	Slides []slide
}

type slide struct {
	Number  int
	Content template.HTML
}

func show(data []byte) ([]byte, error) {
	drawing, err := draw(data)
	if err != nil {
		return nil, err
	}
	d := deck{Title: drawing.Title}
	for i, part := range drawing.Parts {
		d.Slides = append(d.Slides, slide{Number: i + 1, Content: part})
	}
	var drawn bytes.Buffer
	if err := page.Execute(&drawn, d); err != nil {
		return nil, fmt.Errorf("the deck can't be drawn: %w", err)
	}
	return drawn.Bytes(), nil
}

package slides

import (
	"bytes"
	"cmp"
	"fmt"

	"github.com/JaimeStill/spike-go-harness/documents/internal/markdown"
)

const pageHead = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>`

const pageStyle = `</title>
<style>` + markdown.Style + `body { padding: clamp(.5rem, 2vw, 1.5rem); }
main { display: grid; grid-template-columns: minmax(0, 60rem); justify-content: center; gap: clamp(.75rem, 2vw, 1.5rem); }
section { display: flex; flex-direction: column; min-block-size: min(56vw, 33.75rem); padding: clamp(1rem, 4vw, 3rem); border: 1px solid #d1d9e0; border-radius: .5rem; font-size: clamp(1rem, 2vw, 1.25rem); }
.content { flex: 1; min-inline-size: 0; overflow-x: auto; }
.content > :first-child { margin-block-start: 0; }
.number { margin: 0; color: #59636e; font-size: .875rem; text-align: end; }
</style>
</head>
<body>
<main>
`

func show(data []byte) ([]byte, error) {
	drawing, err := draw(data)
	if err != nil {
		return nil, err
	}
	var page bytes.Buffer
	page.WriteString(pageHead + cmp.Or(drawing.Title, "Slides") + pageStyle)
	for i, slide := range drawing.Parts {
		fmt.Fprintf(&page, "<section aria-label=\"Slide %[1]d of %[2]d\">\n<div class=\"content\">\n%[3]s</div>\n"+
			"<p class=\"number\" aria-hidden=\"true\">%[1]d / %[2]d</p>\n</section>\n", i+1, len(drawing.Parts), slide)
	}
	page.WriteString("</main>\n</body>\n</html>\n")
	return page.Bytes(), nil
}

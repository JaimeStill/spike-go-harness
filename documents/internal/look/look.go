package look

import (
	"embed"
	"html/template"
	"strings"
)

const elements = "elements"

//go:embed *.css page.html.tmpl
var files embed.FS

// New returns the template of a page in the styles of elements.css and then of sheet, the name of another of the
// package's CSS files without its .css. The markup defines two templates, both of which are given what the page is
// executed with: title, the text of the page's title, and body, the HTML of its body. The sheets reach the page
// without their comments and line breaks.
//
// The page has no script and loads nothing, and its own Content-Security-Policy allows only its style and data:
// images. New panics when there is no such sheet, or when the markup doesn't parse.
func New(sheet, markup string) *template.Template {
	page := template.Must(template.ParseFS(files, "page.html.tmpl"))
	template.Must(page.New("style").Parse(styles(elements) + "\n" + styles(sheet)))
	return template.Must(page.Parse(markup))
}

func styles(sheet string) string {
	css, err := files.ReadFile(sheet + ".css")
	if err != nil {
		panic(err)
	}
	return strings.Join(strings.Fields(string(css)), " ")
}

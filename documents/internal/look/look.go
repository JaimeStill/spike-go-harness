package look

import (
	"embed"
	"fmt"
	"html/template"
	"regexp"
	"strings"

	"github.com/JaimeStill/spike-go-harness/documents/palette"
)

const (
	tokens   = "tokens"
	elements = "elements"
)

//go:embed *.css page.html.tmpl
var files embed.FS

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// New returns the template of a page in the styles of tokens.css, of elements.css, and then of sheet, the name of
// another of the package's CSS files without its .css. The markup defines two templates, both of which are given
// what the page is executed with: title, the text of the page's title, and body, the HTML of its body. The sheets
// reach the page without their comments and line breaks.
//
// The page has no script and loads nothing, and its own Content-Security-Policy allows only its style and data:
// images. New fails, naming the color, when one of colors has only its light or its dark, or has one that isn't
// written as #rrggbb. It panics when there is no such sheet, or when the markup doesn't parse.
//
// # Which color wins
//
// The page reads its colors and fonts from custom properties on :root, which tokens.css lists and gives their
// defaults. The colors a host gives go in a later cascade layer, so they win over the defaults. All that the page
// holds is in some layer, so a viewer's own style element wins over both, wherever in the page it is: it sets the
// same custom properties, and color-scheme to light or dark, on :root, in no layer. What the sheets mix from a
// color follows, since each mix is in CSS.
func New(sheet, markup string, colors palette.Colors) (*template.Template, error) {
	given, err := declared(colors)
	if err != nil {
		return nil, err
	}
	page := template.New("page.html.tmpl").Funcs(template.FuncMap{"palette": func() []declaration { return given }})
	template.Must(page.ParseFS(files, "page.html.tmpl"))
	template.Must(page.New("style").Parse(styles(tokens) + "\n" + styles(elements) + "\n" + styles(sheet)))
	return template.Must(page.Parse(markup)), nil
}

func styles(sheet string) string {
	css, err := files.ReadFile(sheet + ".css")
	if err != nil {
		panic(err)
	}
	return strings.Join(strings.Fields(string(css)), " ")
}

type declaration struct {
	Name string
	palette.Color
}

func declared(c palette.Colors) ([]declaration, error) {
	var given []declaration
	for _, named := range []struct {
		field, property string
		color           palette.Color
	}{
		{"Bg", "bg", c.Bg}, {"Bg1", "bg-1", c.Bg1}, {"Bg2", "bg-2", c.Bg2},
		{"Border", "border", c.Border}, {"Border2", "border-2", c.Border2},
		{"Fg", "fg", c.Fg}, {"Fg2", "fg-2", c.Fg2}, {"Fg3", "fg-3", c.Fg3},
		{"Red", "red", c.Red}, {"Orange", "orange", c.Orange}, {"Yellow", "yellow", c.Yellow}, {"Green", "green", c.Green},
		{"Cyan", "cyan", c.Cyan}, {"Blue", "blue", c.Blue}, {"Purple", "purple", c.Purple}, {"Magenta", "magenta", c.Magenta},
	} {
		if named.color == (palette.Color{}) {
			continue
		}
		for _, half := range []struct{ name, value, other string }{
			{"Light", named.color.Light, "Dark"}, {"Dark", named.color.Dark, "Light"},
		} {
			if half.value == "" {
				return nil, fmt.Errorf("the palette's %s has a %s and no %s; give it both, or neither for the default",
					named.field, half.other, half.name)
			}
			if !hexColor.MatchString(half.value) {
				return nil, fmt.Errorf("the palette's %s has the %s %q; write it as #rrggbb, such as #1a7f37",
					named.field, half.name, half.value)
			}
		}
		given = append(given, declaration{named.property, named.color})
	}
	return given, nil
}

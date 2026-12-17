package canvas_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/documents/canvas"
	"github.com/JaimeStill/spike-go-harness/documents/palette"
)

var declaration = regexp.MustCompile(`(--[a-z0-9-]+): light-dark\(([^,()]*), ([^,()]*)\);`)

func given(t *testing.T, colors palette.Colors) map[string]palette.Color {
	t.Helper()
	kind, err := canvas.Type(colors)
	if err != nil {
		t.Fatal(err)
	}
	page, err := kind.Show([]byte(board(t, []fields{text("a", 0, 0, "b")})))
	if err != nil {
		t.Fatal(err)
	}
	_, layer, _ := strings.Cut(string(page), "@layer palette { :root {")
	layer, _, _ = strings.Cut(layer, "}")
	found := map[string]palette.Color{}
	for _, match := range declaration.FindAllStringSubmatch(layer, -1) {
		found[match[1]] = palette.Color{Light: match[2], Dark: match[3]}
	}
	return found
}

func TestAHostsPaletteIsWhatThePageDeclares(t *testing.T) {
	a, b := palette.Color{Light: "#a0b1c2", Dark: "#D3E4F5"}, palette.Color{Light: "#010203", Dark: "#0a0B0c"}
	for name, c := range map[string]struct {
		colors palette.Colors
		want   map[string]palette.Color
	}{
		"none": {palette.Colors{}, map[string]palette.Color{}},
		"one":  {palette.Colors{Border2: a}, map[string]palette.Color{"--border-2": a}},
		"all": {
			palette.Colors{Bg: a, Bg1: b, Bg2: a, Border: b, Border2: a, Fg: b, Fg2: a, Fg3: b, Red: a, Orange: b, Yellow: a, Green: b, Cyan: a, Blue: b, Purple: a, Magenta: b},
			map[string]palette.Color{
				"--bg": a, "--bg-1": b, "--bg-2": a, "--border": b, "--border-2": a, "--fg": b, "--fg-2": a, "--fg-3": b,
				"--red": a, "--orange": b, "--yellow": a, "--green": b, "--cyan": a, "--blue": b, "--purple": a, "--magenta": b,
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := given(t, c.colors); !reflect.DeepEqual(got, c.want) {
				t.Errorf("the page declares %v, want %v", got, c.want)
			}
		})
	}
}

func TestAColorThatIsntWholeIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		colors palette.Colors
		says   string
	}{
		"no dark":         {palette.Colors{Red: palette.Color{Light: "#a0b1c2"}}, "canvas: the palette's Red has a Light and no Dark"},
		"no light":        {palette.Colors{Bg2: palette.Color{Dark: "#a0b1c2"}}, "canvas: the palette's Bg2 has a Dark and no Light"},
		"three digits":    {palette.Colors{Fg: palette.Color{Light: "#fff", Dark: "#a0b1c2"}}, `canvas: the palette's Fg has the Light "#fff"; write it as #rrggbb`},
		"a name":          {palette.Colors{Blue: palette.Color{Light: "#a0b1c2", Dark: "blue"}}, `canvas: the palette's Blue has the Dark "blue"; write it as #rrggbb`},
		"a line after":    {palette.Colors{Cyan: palette.Color{Light: "#a0b1c2\n", Dark: "#a0b1c2"}}, `the Light "#a0b1c2\n"`},
		"more than a hex": {palette.Colors{Magenta: palette.Color{Light: "#a0b1c2", Dark: "#a0b1c2;}"}}, `the palette's Magenta has the Dark "#a0b1c2;}"`},
	} {
		t.Run(name, func(t *testing.T) {
			kind, err := canvas.Type(c.colors)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("Type = %v, want an error saying %q", err, c.says)
			}
			if kind.Media != "" || kind.Show != nil {
				t.Errorf("Type = %+v beside its error", kind)
			}
		})
	}
}

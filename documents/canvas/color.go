package canvas

import "regexp"

type color struct{ Name, Hex string }

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	presets  = map[string]string{"1": "red", "2": "orange", "3": "yellow", "4": "green", "5": "cyan", "6": "purple"}
)

func newColor(text string) (c color, known bool) {
	if name, found := presets[text]; found {
		return color{Name: name}, true
	}
	if !hexColor.MatchString(text) {
		return color{}, false
	}
	return color{Hex: text}, true
}

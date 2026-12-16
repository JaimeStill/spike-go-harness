package canvas

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

type color [3]uint8

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	presets  = map[string]color{
		"1": {0xd1, 0x24, 0x2f},
		"2": {0xbc, 0x4c, 0x00},
		"3": {0xbf, 0x87, 0x00},
		"4": {0x1a, 0x7f, 0x37},
		"5": {0x1b, 0x7c, 0x83},
		"6": {0x82, 0x50, 0xdf},
	}
)

const (
	tint       = .12
	lightest   = .3
	redLight   = .2126
	greenLight = .7152
	blueLight  = .0722
)

func newColor(text string) (c color, known bool) {
	if c, known = presets[text]; known || !hexColor.MatchString(text) {
		return c, known
	}
	v, err := strconv.ParseUint(text[1:], 16, 32)
	return color{uint8(v >> 16), uint8(v >> 8), uint8(v)}, err == nil
}

func (c color) line() string {
	r, g, b := linear(c[0]), linear(c[1]), linear(c[2])
	if light := redLight*r + greenLight*g + blueLight*b; light > lightest {
		c = color{encoded(r * lightest / light), encoded(g * lightest / light), encoded(b * lightest / light)}
	}
	return c.hex()
}

func (c color) fill() string {
	for i, v := range c {
		c[i] = uint8(math.Round(255 - tint*(255-float64(v))))
	}
	return c.hex()
}

func (c color) veil() string { return fmt.Sprintf("rgb(%d %d %d / .1)", c[0], c[1], c[2]) }

func (c color) hex() string { return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) }

func linear(v uint8) float64 {
	s := float64(v) / 255
	if s <= .04045 {
		return s / 12.92
	}
	return math.Pow((s+.055)/1.055, 2.4)
}

func encoded(v float64) uint8 {
	if v <= .0031308 {
		return uint8(math.Round(255 * 12.92 * v))
	}
	return uint8(math.Round(255 * (1.055*math.Pow(v, 1/2.4) - .055)))
}

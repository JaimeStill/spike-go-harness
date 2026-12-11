package wordimage_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/wordimage"
)

const (
	cell = 12
	edge = 4
)

func row(img image.Image, y int) string {
	var b strings.Builder
	for x := cell / 2; x < img.Bounds().Dx(); x += cell {
		if color.GrayModel.Convert(img.At(x, y*cell+cell/2)).(color.Gray).Y == 0 {
			b.WriteByte('#')
		} else {
			b.WriteByte('.')
		}
	}
	return b.String()
}

func TestPNG_DrawsTheWordsLetters(t *testing.T) {
	data, err := wordimage.PNG("TO")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"...................",
		"....#####..###.....",
		"......#...#...#....",
		"......#...#...#....",
		"......#...#...#....",
		"......#...#...#....",
		"......#...#...#....",
		"......#....###.....",
		"...................",
	}
	for i, w := range want {
		if got := row(img, edge-1+i); got != w {
			t.Errorf("row %d = %s, want %s", i, got, w)
		}
	}
}

func TestPNG_RefusesALetterItCantDraw(t *testing.T) {
	if data, err := wordimage.PNG("QUIZ"); err == nil || !strings.Contains(err.Error(), "'Q'") {
		t.Errorf("PNG = %d bytes, %v, want an error naming 'Q'", len(data), err)
	}
}

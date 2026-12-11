package wordimage

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
)

const (
	pixel  = 12
	margin = 4
)

var glyphs = map[rune][7]string{
	'A': {".###.", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
	'C': {".###.", "#...#", "#....", "#....", "#....", "#...#", ".###."},
	'D': {"####.", "#...#", "#...#", "#...#", "#...#", "#...#", "####."},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'F': {"#####", "#....", "#....", "####.", "#....", "#....", "#...."},
	'G': {".###.", "#...#", "#....", "#.###", "#...#", "#...#", ".###."},
	'I': {".###.", "..#..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'L': {"#....", "#....", "#....", "#....", "#....", "#....", "#####"},
	'M': {"#...#", "##.##", "#.#.#", "#.#.#", "#...#", "#...#", "#...#"},
	'N': {"#...#", "##..#", "#.#.#", "#..##", "#...#", "#...#", "#...#"},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'S': {".####", "#....", "#....", ".###.", "....#", "....#", "####."},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'W': {"#...#", "#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
}

// PNG returns a PNG of word, in black on white, its letters in one row. It refuses a letter it has no
// drawing of: it has the capitals A to G, I, L to P, R to U, and W.
func PNG(word string) ([]byte, error) {
	letters := []rune(word)
	img := image.NewGray(image.Rect(0, 0, (2*margin+6*len(letters)-1)*pixel, (2*margin+7)*pixel))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for n, letter := range letters {
		glyph, ok := glyphs[letter]
		if !ok {
			return nil, fmt.Errorf("wordimage: no glyph draws %q", letter)
		}
		for y, row := range glyph {
			for x, cell := range row {
				if cell != '#' {
					continue
				}
				left, top := (margin+6*n+x)*pixel, (margin+y)*pixel
				for py := top; py < top+pixel; py++ {
					clear(img.Pix[py*img.Stride+left : py*img.Stride+left+pixel])
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

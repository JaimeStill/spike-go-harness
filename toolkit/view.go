package toolkit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	mostSent    = 5 << 20
	mostDecoded = 64_000_000
	jpegQuality = 95
	sniffed     = 512
)

var viewable = map[string]string{
	"image/png":  "PNG",
	"image/jpeg": "JPEG",
	"image/gif":  "GIF",
	"image/webp": "WebP",
}

// View returns the image tool, fs_view, which reads a PNG, JPEG, GIF, or WebP file and returns it as an
// image the model sees. It takes a path as the file tools do, under the same permissions, and with the
// same rules for a path that Files describes. It names its path argument as its key, declares that it is
// read-only and replay-safe, and panics when its Call has no Scratch.
//
// It types a file by its bytes, not its name, and refuses any other type, SVG included. Its result is a
// line of text, with the file's name, type, size, and dimensions, followed by the image, as a base64 data
// URL. An image of at most 5 MiB is sent unchanged. A larger PNG or JPEG is shrunk to fit, keeping its
// aspect ratio and its format, a JPEG at quality 95: its pixels are halved until it is encoded in 5 MiB or
// less, and the line gives both sizes and both dimensions. One of more than 64 megapixels isn't decoded,
// and a larger GIF or WebP is refused.
func (t *Toolkit) View() tool.Tool {
	return defineResult(t, "view", tool.Tool{
		Name: "fs_view",
		Description: "Shows you an image file: PNG, JPEG, GIF, or WebP. A PNG or JPEG larger than 5 MiB is shrunk to fit, " +
			"and any other image larger than that is refused. fs_read reads text.",
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `},` +
			`"required":["path"],"additionalProperties":false}`),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
	}, view)
}

func view(ctx context.Context, s *scope, a located) (tool.Result, error) {
	found, f, err := s.openFile(ctx, a.Path)
	if err != nil {
		return tool.Result{}, err
	}
	defer found.close()
	defer func() { _ = f.Close() }()

	head := make([]byte, sniffed)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return tool.Result{}, cause(err)
	}
	kind := mediaType(head[:n])
	format, ok := viewable[kind]
	if !ok {
		return tool.Result{}, fmt.Errorf("it is %s, not an image fs_view shows: PNG, JPEG, GIF, or WebP", kind)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return tool.Result{}, cause(err)
	}
	data, err := io.ReadAll(io.LimitReader(f, mostSent+1))
	if err != nil {
		return tool.Result{}, cause(err)
	}
	name := filepath.Base(a.Path)
	if len(data) <= mostSent {
		w, h, err := dimensions(format, data)
		if err != nil {
			return tool.Result{}, fmt.Errorf("it isn't a valid %s: %w", format, err)
		}
		line := fmt.Sprintf("%s · %s · %s, sent unchanged · %d×%d", name, kind, size(int64(len(data))), w, h)
		return viewed(line, kind, data), nil
	}
	info, err := f.Stat()
	if err != nil {
		return tool.Result{}, cause(err)
	}
	if format != "PNG" && format != "JPEG" {
		return tool.Result{}, fmt.Errorf("it is a %s of %s, more than the 5 MiB fs_view sends, and only a PNG or JPEG can be shrunk",
			format, size(info.Size()))
	}
	small, from, to, err := shrink(ctx, f, format)
	if err != nil {
		return tool.Result{}, err
	}
	line := fmt.Sprintf("%s · %s · %s → %s · %d×%d → %d×%d", name, kind, size(info.Size()), size(int64(len(small))),
		from.X, from.Y, to.X, to.Y)
	return viewed(line, kind, small), nil
}

func mediaType(head []byte) string {
	detected := http.DetectContentType(head)
	if kind, _, err := mime.ParseMediaType(detected); err == nil {
		return kind
	}
	return detected
}

func viewed(line, kind string, data []byte) tool.Result {
	return tool.Result{Parts: []protocol.ContentPart{
		protocol.InputText{Text: line},
		protocol.InputImage{ImageURL: protocol.DataURL(kind, data)},
	}}
}

func size(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
}

func dimensions(format string, data []byte) (int, int, error) {
	var config image.Config
	var err error
	r := bytes.NewReader(data)
	switch format {
	case "PNG":
		config, err = png.DecodeConfig(r)
	case "JPEG":
		config, err = jpeg.DecodeConfig(r)
	case "GIF":
		config, err = gif.DecodeConfig(r)
	default:
		return webpDimensions(data)
	}
	return config.Width, config.Height, err
}

func webpDimensions(data []byte) (int, int, error) {
	if len(data) < 30 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, errors.New("its header is cut short")
	}
	chunk, body := string(data[12:16]), data[20:]
	switch chunk {
	case "VP8X":
		return 1 + int(uint24(body[4:7])), 1 + int(uint24(body[7:10])), nil
	case "VP8 ":
		if body[3] != 0x9d || body[4] != 0x01 || body[5] != 0x2a {
			return 0, 0, errors.New("its VP8 frame has no start code")
		}
		return int(binary.LittleEndian.Uint16(body[6:8]) & 0x3fff), int(binary.LittleEndian.Uint16(body[8:10]) & 0x3fff), nil
	case "VP8L":
		if body[0] != 0x2f {
			return 0, 0, errors.New("its VP8L chunk has no signature")
		}
		bits := binary.LittleEndian.Uint32(body[1:5])
		return 1 + int(bits&0x3fff), 1 + int(bits>>14&0x3fff), nil
	}
	return 0, 0, fmt.Errorf("its first chunk, %q, isn't VP8, VP8L, or VP8X", chunk)
}

func uint24(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
}

func shrink(ctx context.Context, f *os.File, format string) ([]byte, image.Point, image.Point, error) {
	decodeConfig, decode := png.DecodeConfig, png.Decode
	if format == "JPEG" {
		decodeConfig, decode = jpeg.DecodeConfig, jpeg.Decode
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, image.Point{}, image.Point{}, cause(err)
	}
	config, err := decodeConfig(bufio.NewReader(f))
	if err != nil {
		return nil, image.Point{}, image.Point{}, fmt.Errorf("it can't be decoded as a %s: %w", format, err)
	}
	pixels := int64(config.Width) * int64(config.Height)
	if pixels > mostDecoded {
		return nil, image.Point{}, image.Point{}, fmt.Errorf("it is %d×%d, more than the 64 megapixels fs_view decodes to shrink an image",
			config.Width, config.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, image.Point{}, image.Point{}, cause(err)
	}
	src, err := decode(bufio.NewReader(f))
	if err != nil {
		return nil, image.Point{}, image.Point{}, fmt.Errorf("it can't be decoded as a %s: %w", format, err)
	}
	from := src.Bounds().Size()
	for bound := int64(from.X) * int64(from.Y) / 2; bound >= 1; bound /= 2 {
		if err := ctx.Err(); err != nil {
			return nil, image.Point{}, image.Point{}, err
		}
		w, h := fitSize(from.X, from.Y, bound)
		dst := boxResize(src, w, h)
		var b bytes.Buffer
		if format == "PNG" {
			err = png.Encode(&b, dst)
		} else {
			err = jpeg.Encode(&b, dst, &jpeg.Options{Quality: jpegQuality})
		}
		if err != nil {
			return nil, image.Point{}, image.Point{}, fmt.Errorf("it can't be encoded as a %s: %w", format, err)
		}
		if b.Len() <= mostSent {
			return b.Bytes(), from, image.Pt(w, h), nil
		}
	}
	return nil, image.Point{}, image.Point{}, errors.New("it can't be shrunk to 5 MiB")
}

func fitSize(w, h int, bound int64) (int, int) {
	long, short := w, h
	if h > w {
		long, short = h, w
	}
	side := func(l int) int { return max(1, int(int64(l)*int64(short)/int64(long))) }
	l := int(float64(long) * math.Sqrt(float64(bound)/(float64(w)*float64(h))))
	l = max(1, min(l, long))
	if side(l) == 1 {
		l = int(min(int64(long), bound))
	} else {
		for l > 1 && int64(l)*int64(side(l)) > bound {
			l--
		}
		for l < long && int64(l+1)*int64(side(l+1)) <= bound {
			l++
		}
	}
	if h > w {
		return side(l), l
	}
	return l, side(l)
}

type tap struct {
	i int
	w float64
}

func taps(src, dst int) [][]tap {
	scale := float64(src) / float64(dst)
	out := make([][]tap, dst)
	for j := range out {
		lo, hi := float64(j)*scale, float64(j+1)*scale
		for i := int(lo); i < src && float64(i) < hi; i++ {
			if w := min(hi, float64(i+1)) - max(lo, float64(i)); w > 0 {
				out[j] = append(out[j], tap{i, w / scale})
			}
		}
	}
	return out
}

func boxResize(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sw := b.Dx()
	gray, isGray := src.(*image.Gray)
	ch, unit := 4, 257.0
	if isGray {
		ch, unit = 1, 1
	}
	rgba64, isRGBA64 := src.(image.RGBA64Image)
	row := make([]float64, sw*ch)
	read := func(y int) {
		sy := b.Min.Y + y
		switch {
		case isGray:
			off := gray.PixOffset(b.Min.X, sy)
			for x := range sw {
				row[x] = float64(gray.Pix[off+x])
			}
		case isRGBA64:
			for x := range sw {
				c := rgba64.RGBA64At(b.Min.X+x, sy)
				row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = float64(c.R), float64(c.G), float64(c.B), float64(c.A)
			}
		default:
			for x := range sw {
				r, g, bl, a := src.At(b.Min.X+x, sy).RGBA()
				row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = float64(r), float64(g), float64(bl), float64(a)
			}
		}
	}
	xs, ys := taps(sw, w), taps(b.Dy(), h)
	acc := make([]float64, w*ch)
	var pix []uint8
	var stride int
	var dst image.Image
	if isGray {
		g := image.NewGray(image.Rect(0, 0, w, h))
		pix, stride, dst = g.Pix, g.Stride, g
	} else {
		r := image.NewRGBA(image.Rect(0, 0, w, h))
		pix, stride, dst = r.Pix, r.Stride, r
	}
	for dy, ty := range ys {
		clear(acc)
		for _, t := range ty {
			read(t.i)
			for dx, tx := range xs {
				for _, u := range tx {
					wt := t.w * u.w
					for c := range ch {
						acc[dx*ch+c] += wt * row[u.i*ch+c]
					}
				}
			}
		}
		out := pix[dy*stride:]
		for i, v := range acc {
			out[i] = uint8(min(255, math.Round(v/unit)))
		}
	}
	return dst
}

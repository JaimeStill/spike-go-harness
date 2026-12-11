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
	"image/draw"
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
	short := errors.New("its header is cut short")
	if len(data) < 20 {
		return 0, 0, short
	}
	chunk, body := string(data[12:16]), data[20:]
	needed, ok := map[string]int{"VP8X": 10, "VP8 ": 10, "VP8L": 5}[chunk]
	switch {
	case !ok:
		return 0, 0, fmt.Errorf("its first chunk, %q, isn't VP8, VP8L, or VP8X", chunk)
	case len(body) < needed:
		return 0, 0, short
	case chunk == "VP8X":
		return 1 + int(uint24(body[4:7])), 1 + int(uint24(body[7:10])), nil
	case chunk == "VP8L":
		if body[0] != 0x2f {
			return 0, 0, errors.New("its VP8L chunk has no signature")
		}
		bits := binary.LittleEndian.Uint32(body[1:5])
		return 1 + int(bits&0x3fff), 1 + int(bits>>14&0x3fff), nil
	}
	if body[3] != 0x9d || body[4] != 0x01 || body[5] != 0x2a {
		return 0, 0, errors.New("its VP8 frame has no start code")
	}
	return int(binary.LittleEndian.Uint16(body[6:8]) & 0x3fff), int(binary.LittleEndian.Uint16(body[8:10]) & 0x3fff), nil
}

func uint24(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
}

func shrink(ctx context.Context, f *os.File, format string) (small []byte, from, to image.Point, err error) {
	decodeConfig, decode := png.DecodeConfig, png.Decode
	encode := png.Encode
	if format == "JPEG" {
		decodeConfig, decode = jpeg.DecodeConfig, jpeg.Decode
		encode = func(w io.Writer, img image.Image) error {
			return jpeg.Encode(w, img, &jpeg.Options{Quality: jpegQuality})
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, from, to, cause(err)
	}
	config, err := decodeConfig(bufio.NewReader(f))
	if err != nil {
		return nil, from, to, fmt.Errorf("it can't be decoded as a %s: %w", format, err)
	}
	if int64(config.Width)*int64(config.Height) > mostDecoded {
		return nil, from, to, fmt.Errorf("it is %d×%d, more than the 64 megapixels fs_view decodes to shrink an image",
			config.Width, config.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, from, to, cause(err)
	}
	src, err := decode(bufio.NewReader(f))
	if err != nil {
		return nil, from, to, fmt.Errorf("it can't be decoded as a %s: %w", format, err)
	}
	from = src.Bounds().Size()
	for share := 0.5; ; share /= 2 {
		if err := ctx.Err(); err != nil {
			return nil, from, to, err
		}
		side := math.Sqrt(share)
		to = image.Pt(max(1, int(float64(from.X)*side)), max(1, int(float64(from.Y)*side)))
		var b bytes.Buffer
		if err := encode(&b, boxResize(src, to)); err != nil {
			return nil, from, to, fmt.Errorf("it can't be encoded as a %s: %w", format, err)
		}
		if b.Len() <= mostSent {
			return b.Bytes(), from, to, nil
		}
	}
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

func canvas(like image.Image, w, h int) (img draw.Image, pix []uint8, channels int) {
	if _, ok := like.(*image.Gray); ok {
		gray := image.NewGray(image.Rect(0, 0, w, h))
		return gray, gray.Pix, 1
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	return rgba, rgba.Pix, 4
}

func boxResize(src image.Image, to image.Point) image.Image {
	from := src.Bounds()
	row, read, channels := canvas(src, from.Dx(), 1)
	dst, pix, _ := canvas(src, to.X, to.Y)
	across := taps(from.Dx(), to.X)
	sums := make([]float64, to.X*channels)
	for y, down := range taps(from.Dy(), to.Y) {
		clear(sums)
		for _, d := range down {
			draw.Draw(row, row.Bounds(), src, image.Pt(from.Min.X, from.Min.Y+d.i), draw.Src)
			for x, as := range across {
				for _, a := range as {
					weight := d.w * a.w
					for c := range channels {
						sums[x*channels+c] += weight * float64(read[a.i*channels+c])
					}
				}
			}
		}
		for i, sum := range sums {
			pix[y*len(sums)+i] = uint8(math.Round(sum))
		}
	}
	return dst
}

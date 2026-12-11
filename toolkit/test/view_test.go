package toolkit_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const mostSent = 5 << 20

var (
	webpLossless = decoded("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	webpLossy    = decoded("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	webpSmallest = decoded("UklGRhIAAABXRUJQVlA4TAYAAAAvQWxvAGs=")
	webpExtended = decoded("UklGRkoAAABXRUJQVlA4WAoAAAAQAAAAAAAAAAAAQUxQSAwAAAARBxAR/Q9ERP8DAABWUDggGAAAABQBAJ0BKgEAAQAAAP4AAA3AAP7mtQAAAA==")
)

func decoded(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func gradient(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x * 40), uint8(y * 60), 90, 255})
		}
	}
	return img
}

func noise(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	_, _ = rand.NewChaCha8([32]byte{7}).Read(img.Pix)
	return img
}

func checkered(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			switch {
			case x >= w/2:
				img.Pix[y*img.Stride+x] = 200
			case (x+y)%2 == 0:
				img.Pix[y*img.Stride+x] = 255
			}
		}
	}
	return img
}

func opaque(src image.Image) *image.RGBA {
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
	return img
}

func encoded(t *testing.T, format string, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 100})
	case "gif":
		err = gif.Encode(&b, img, &gif.Options{NumColors: 256})
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func spoken(size int) string {
	switch {
	case size < 1<<10:
		return fmt.Sprintf("%d B", size)
	case size < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(size)/(1<<10))
	}
	return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
}

func filled(data []byte) []byte {
	return append(bytes.Clone(data), make([]byte, mostSent-len(data))...)
}

func padded(data []byte) string {
	return string(filled(data)) + "\x00"
}

func luminance(t *testing.T, data []byte) []byte {
	t.Helper()
	_, segment, ok := bytes.Cut(data, []byte{0xff, 0xdb})
	if !ok || len(segment) < 67 || segment[2] != 0 {
		t.Fatal("the JPEG has no 8-bit luminance table first in its DQT segment")
	}
	return segment[3:67]
}

func pngHeader(w, h uint32) []byte {
	ihdr := binary.BigEndian.AppendUint32(nil, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 2, 0, 0, 0)
	chunk := append([]byte("IHDR"), ihdr...)
	out := append([]byte("\x89PNG\r\n\x1a\n"), binary.BigEndian.AppendUint32(nil, uint32(len(ihdr)))...)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func (f *fixture) view(t *testing.T, path string) (string, string, []byte) {
	t.Helper()
	res, err := f.call(t.Context(), t, "fs_view", args{"path": path})
	if err != nil {
		t.Fatalf("fs_view %s: %v", path, err)
	}
	if len(res.Parts) != 2 {
		t.Fatalf("fs_view %s returned %d parts, want a line and an image", path, len(res.Parts))
	}
	line, ok := res.Parts[0].(protocol.InputText)
	if !ok {
		t.Fatalf("fs_view %s returned %T first, want text", path, res.Parts[0])
	}
	img, ok := res.Parts[1].(protocol.InputImage)
	if !ok {
		t.Fatalf("fs_view %s returned %T second, want an image", path, res.Parts[1])
	}
	kind, data, ok := strings.Cut(strings.TrimPrefix(img.ImageURL, "data:"), ";base64,")
	if !ok {
		t.Fatalf("fs_view %s sent %.40q, want a base64 data URL", path, img.ImageURL)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	return line.Text, kind, raw
}

func TestViewIsAToolOfItsOwn(t *testing.T) {
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	files := kit.Files()
	if len(files) != 6 {
		t.Errorf("Files returned %d tools, want 6", len(files))
	}
	for _, declared := range files {
		if declared.Name == "fs_view" {
			t.Error("Files returned fs_view")
		}
	}
	if got := kit.View().Name; got != "fs_view" {
		t.Errorf("View returned %s, want fs_view", got)
	}
}

func TestAnImageWithinTheLimitIsSentUnchanged(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	smallPNG, smallJPEG := encoded(t, "png", gradient(4, 3)), encoded(t, "jpeg", gradient(6, 2))
	smallGIF := encoded(t, "gif", image.NewPaletted(image.Rect(0, 0, 5, 2), palette.Plan9))
	for _, c := range []struct {
		name, kind string
		data       []byte
		w, h       int
	}{
		{"small.png", "image/png", smallPNG, 4, 3},
		{"small.jpg", "image/jpeg", smallJPEG, 6, 2},
		{"small.gif", "image/gif", smallGIF, 5, 2},
		{"lossless.webp", "image/webp", webpLossless, 1, 1},
		{"lossy.webp", "image/webp", webpLossy, 1, 1},
		{"extended.webp", "image/webp", webpExtended, 1, 1},
		{"smallest.webp", "image/webp", webpSmallest, 11330, 446},
		{"named.txt", "image/png", encoded(t, "png", gradient(2, 7)), 2, 7},
		{"full.png", "image/png", filled(smallPNG), 4, 3},
		{"full.jpg", "image/jpeg", filled(smallJPEG), 6, 2},
		{"full.gif", "image/gif", filled(smallGIF), 5, 2},
		{"full.webp", "image/webp", filled(webpLossless), 1, 1},
	} {
		put(t, f.path(c.name), string(c.data))
		line, kind, data := f.view(t, c.name)
		want := fmt.Sprintf("%s · %s · %s, sent unchanged · %d×%d", c.name, c.kind, spoken(len(c.data)), c.w, c.h)
		if line != want {
			t.Errorf("fs_view %s said %q, want %q", c.name, line, want)
		}
		if kind != c.kind || !bytes.Equal(data, c.data) {
			t.Errorf("fs_view %s sent %d bytes of %s, want the file's %d bytes of %s", c.name, len(data), kind, len(c.data), c.kind)
		}
	}
	for name, small := range map[string][]byte{"over.png": smallPNG, "over.jpg": smallJPEG} {
		put(t, f.path(name), padded(small))
		if line, _, data := f.view(t, name); strings.Contains(line, "sent unchanged") || len(data) > mostSent {
			t.Errorf("fs_view %s, a byte over the limit, said %q and sent %d bytes, want it shrunk", name, line, len(data))
		}
	}
	for name, small := range map[string][]byte{"over.gif": smallGIF, "over.webp": webpLossless} {
		put(t, f.path(name), padded(small))
		if _, err := f.call(t.Context(), t, "fs_view", args{"path": name}); err == nil || !strings.Contains(err.Error(), "more than the 5 MiB") {
			t.Errorf("fs_view %s, a byte over the limit, returned the error %v, want it refused for its size", name, err)
		}
	}
}

func TestALargePNGOrJPEGIsShrunkByAveragingItsPixels(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	var reference bytes.Buffer
	if err := jpeg.Encode(&reference, gradient(8, 8), &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, format, kind string
		img                image.Image
	}{
		{"plot.png", "png", "image/png", opaque(checkered(100, 160))},
		{"scan.png", "png", "image/png", checkered(160, 100)},
		{"photo.jpg", "jpeg", "image/jpeg", opaque(checkered(160, 100))},
	} {
		put(t, f.path(c.name), padded(encoded(t, c.format, c.img)))
		line, kind, data := f.view(t, c.name)
		got, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || format != c.format || kind != c.kind {
			t.Fatalf("fs_view %s sent a %s as %s: %v", c.name, format, kind, err)
		}
		if c.format == "jpeg" {
			if got, want := luminance(t, data), luminance(t, reference.Bytes()); !bytes.Equal(got, want) {
				t.Errorf("fs_view %s sent a JPEG with the luminance table %v, want quality 95's, %v", c.name, got, want)
			}
		}
		from, to := c.img.Bounds().Size(), got.Bounds().Size()
		if 2*to.X*to.Y > from.X*from.Y || 20*to.X*to.Y < 9*from.X*from.Y || math.Abs(float64(to.X*from.Y-to.Y*from.X)) > float64(max(from.X, from.Y)) {
			t.Errorf("fs_view %s shrank %v to %v, want half its pixels at the same aspect", c.name, from, to)
		}
		if want := fmt.Sprintf("%s · %s · 5.0 MiB → %s · %d×%d → %d×%d", c.name, c.kind, spoken(len(data)), from.X, from.Y, to.X, to.Y); line != want {
			t.Errorf("fs_view %s said %q, want %q", c.name, line, want)
		}
		for y := range to.Y {
			for _, x := range []int{y % (to.X/2 - 8), to.X - 1 - y%(to.X/2-8)} {
				low, high := 40, 215
				if x > to.X/2 {
					low, high = 196, 204
				}
				if v := int(color.GrayModel.Convert(got.At(x, y)).(color.Gray).Y); v < low || v > high {
					t.Fatalf("fs_view %s sent a gray of %d at %d,%d, want %d to %d, the average of the pixels there", c.name, v, x, y, low, high)
				}
			}
		}
	}
}

func TestAnImageIsHalvedUntilItFits(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("noise.png"), string(encoded(t, "png", noise(1400, 1900))))
	_, _, data := f.view(t, "noise.png")
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > mostSent || config.Width > 700 || config.Width < 699 || config.Height > 950 || config.Height < 949 {
		t.Errorf("fs_view sent %d×%d in %d bytes, want 1400×1900 halved twice, in at most 5 MiB", config.Width, config.Height, len(data))
	}
}

func TestWhatCantBeSentIsRefused(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	for name, c := range map[string]struct {
		content string
		reasons []string
	}{
		"large.gif":  {padded(encoded(t, "gif", image.NewPaletted(image.Rect(0, 0, 2, 2), palette.Plan9))), []string{"GIF", "5.0 MiB", "only a PNG or JPEG"}},
		"large.webp": {padded(webpLossless), []string{"WebP", "5.0 MiB", "only a PNG or JPEG"}},
		"broken.png": {padded([]byte("\x89PNG\r\n\x1a\n")), []string{"can't be decoded as a PNG"}},
		"broken.jpg": {padded([]byte("\xff\xd8\xff\xe0")), []string{"can't be decoded as a JPEG"}},
		"huge.png":   {padded(pngHeader(9000, 9000)), []string{"9000×9000", "64 megapixels"}},
		"cut.png":    {"\x89PNG\r\n\x1a\n", []string{"isn't a valid PNG"}},
		"cut.webp":   {string(webpLossless[:16]), []string{"isn't a valid WebP"}},
		"plain.svg":  {`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"/>`, []string{"text/plain", "PNG, JPEG, GIF, or WebP"}},
		"xml.svg":    {`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`, []string{"text/xml", "PNG, JPEG, GIF, or WebP"}},
		"notes.txt":  {"some notes\n", []string{"text/plain", "PNG, JPEG, GIF, or WebP"}},
		"bitmap.png": {"BM" + strings.Repeat("\x00", 60), []string{"image/bmp", "PNG, JPEG, GIF, or WebP"}},
		"empty.png":  {"", []string{"text/plain"}},
	} {
		put(t, f.path(name), c.content)
		f.refused(t, "fs_view", args{"path": name}, append([]string{"can't view " + name}, c.reasons...)...)
	}
	f.refused(t, "fs_view", args{"path": "."}, "fs_list")
	f.refused(t, "fs_view", args{"path": "none.png"}, "doesn't exist")
}

func TestViewHoldsToThePermissions(t *testing.T) {
	outside := dir(t)
	closed := filepath.Join(outside, "closed")
	picture := string(encoded(t, "png", gradient(3, 3)))
	put(t, filepath.Join(outside, "open.png"), picture)
	hidden := put(t, filepath.Join(closed, "hidden.png"), picture)
	f := setUp(t, toolkit.Permissions{Restrict: []string{closed}})
	if line, _, _ := f.view(t, filepath.Join(outside, "open.png")); !strings.HasPrefix(line, "open.png · image/png") {
		t.Errorf("fs_view of a file outside the space said %q", line)
	}
	f.refused(t, "fs_view", args{"path": hidden}, "the host restricts it")
	for _, path := range toolkit.Credentials() {
		if rest, ok := strings.CutPrefix(path, "~/"); ok {
			put(t, filepath.Join(f.home, rest), picture)
			f.refused(t, "fs_view", args{"path": path}, "credentials")
			break
		}
	}
	_, other := f.another(t)
	if err := other.WriteFile("other.png", []byte(picture), 0o600); err != nil {
		t.Fatal(err)
	}
	f.refused(t, "fs_view", args{"path": filepath.Join("..", filepath.Base(other.Name()), "other.png")}, "other sessions")
	f.refused(t, "fs_view", args{"path": "/proc/self/environ"}, "/proc")
}

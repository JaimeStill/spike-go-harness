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
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"net/http"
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

func noise(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	_, _ = rand.NewChaCha8([32]byte{7}).Read(img.Pix)
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

func encoded(t *testing.T, format string, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, img)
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

func padded(data []byte) string {
	return string(data) + strings.Repeat("\x00", mostSent+1-len(data))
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
	paletted := image.NewPaletted(image.Rect(0, 0, 5, 2), palette.Plan9)
	for _, c := range []struct {
		name, kind string
		data       []byte
		w, h       int
	}{
		{"small.png", "image/png", encoded(t, "png", gradient(4, 3)), 4, 3},
		{"small.jpg", "image/jpeg", encoded(t, "jpeg", gradient(6, 2)), 6, 2},
		{"small.gif", "image/gif", encoded(t, "gif", paletted), 5, 2},
		{"lossless.webp", "image/webp", webpLossless, 1, 1},
		{"lossy.webp", "image/webp", webpLossy, 1, 1},
		{"extended.webp", "image/webp", webpExtended, 1, 1},
		{"named.txt", "image/png", encoded(t, "png", gradient(2, 7)), 2, 7},
	} {
		put(t, f.path(c.name), string(c.data))
		line, kind, data := f.view(t, c.name)
		want := fmt.Sprintf("%s · %s · %d B, sent unchanged · %d×%d", c.name, c.kind, len(c.data), c.w, c.h)
		if line != want {
			t.Errorf("fs_view %s said %q, want %q", c.name, line, want)
		}
		if kind != c.kind || !bytes.Equal(data, c.data) {
			t.Errorf("fs_view %s sent %d bytes of %s, want the file's %d bytes of %s", c.name, len(data), kind, len(c.data), c.kind)
		}
	}
}

func TestALargePNGOrJPEGIsShrunkToFit(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	for _, c := range []struct {
		name, format, kind string
		w, h               int
	}{
		{"plot.png", "png", "image/png", 1130, 1700},
		{"photo.jpg", "jpeg", "image/jpeg", 2100, 1350},
	} {
		original := encoded(t, c.format, noise(c.w, c.h))
		if len(original) <= mostSent {
			t.Fatalf("the %s fixture is %d bytes, within the limit", c.format, len(original))
		}
		put(t, f.path(c.name), string(original))
		line, kind, data := f.view(t, c.name)
		if kind != c.kind || http.DetectContentType(data) != c.kind {
			t.Errorf("fs_view %s sent %s, typed by its bytes as %s, want %s", c.name, kind, http.DetectContentType(data), c.kind)
		}
		if len(data) > mostSent {
			t.Errorf("fs_view %s sent %d bytes, more than 5 MiB", c.name, len(data))
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != c.format {
			t.Fatalf("fs_view %s sent a %s: %v", c.name, format, err)
		}
		w, h := config.Width, config.Height
		if w >= c.w || h >= c.h || math.Abs(float64(w*c.h-h*c.w)) > float64(max(c.w, c.h)) {
			t.Errorf("fs_view %s shrank %d×%d to %d×%d, want it smaller at the same aspect", c.name, c.w, c.h, w, h)
		}
		want := fmt.Sprintf("%s · %s · %.1f MiB → %.1f MiB · %d×%d → %d×%d", c.name, c.kind,
			float64(len(original))/(1<<20), float64(len(data))/(1<<20), c.w, c.h, w, h)
		if line != want {
			t.Errorf("fs_view %s said %q, want %q", c.name, line, want)
		}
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

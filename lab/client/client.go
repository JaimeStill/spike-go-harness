package client

import (
	"embed"
	"io/fs"
)

// Entry is the manifest key of the client's entry module, one of Vite's
// inputs.
const Entry = "src/main.ts"

// RenderBlocking lists the manifest keys of the modules the shell loads
// with blocking="render" ahead of [Entry], each another of Vite's inputs,
// in the order they must run: the theme module, which applies the reader's
// stored theme choice to the root element, then the page module, which
// draws the application page into the shell's empty <body>.
var RenderBlocking = []string{"src/theme.ts", "src/page.ts"}

// Policy is the Content-Security-Policy the service sends with the page, as
// web-components' "Rendering HTML and SVG" asks of a page that renders an
// artifact: the page loads no frame by address, so a rendered page whose
// scripts run can't leave for any address with what it holds; it loads
// images only from the service and from data: and blob: URLs; it holds no
// <object> or <embed>; and no page frames it. It limits no script, style,
// font, or connection, as a srcdoc frame inherits it and would lose its own.
const Policy = "frame-src 'none'; img-src 'self' data: blob:; object-src 'none'; frame-ancestors 'none'"

//go:embed all:dist
var dist embed.FS

// Dist returns the build's output directory, the root web.NewClient reads
// .vite/manifest.json and the assets from.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

package artifact

import "strings"

const standsAlone = " must hold everything it needs, with its styles, scripts, and fonts inside the file and its images as data: URLs: " +
	"expect a viewer to load nothing from outside it."

// HTML returns the type of an HTML page, text/html, named .html. A page is expected to hold everything it needs,
// and Create tells a model so. The type has no Show, since the file is a page already.
//
// # Libraries
//
// The argument libraries names the sites that the host's viewer lets a page load libraries from once the person
// runs the page's scripts. With none, Create says that a page loads nothing from outside its file. With some, it
// names them, and the check's note leaves out what they cover.
//
// Each is the start of a URL, such as https://cdnjs.cloudflare.com/ajax/libs/: https, a host, perhaps with a
// port, and at most a path, with no user, query, fragment, wildcard, or . or .. segment, and with any character
// that a URL escapes already escaped. It stands for that path and everything below it. HTML fails on any other.
//
// # The check
//
// Check refuses nothing. Its note names the references outside the file that opening it would load: scripts and
// the imports that open a module, import maps, stylesheets and preloads, images, media, frames, and what styles
// import or name by url(). A relative URL is one, and a link to follow, a data: or blob: URL, and a fragment are
// not. The note names the first five, each cut when long, counts up to 100, and asks for another save. It is a
// hint and no security control: it doesn't see what a script loads as it runs, and a file it finds nothing in may
// still load something. The same bytes give the same note.
//
// The note leaves out a page's scripts, module imports, import map addresses, stylesheets, and @font-face fonts
// that are under a library: the same host, over https, at its path or below, once .. segments are resolved. It
// still names an image, media, or a frame from there, an http: or protocol-relative URL, and a URL of more than
// 1 KiB.
func HTML(libraries []string) (Type, error) {
	allowed, err := newLibraries(libraries)
	if err != nil {
		return Type{}, err
	}
	create := "An HTML page" + standsAlone + " Make a page useful before its scripts run, since a viewer may hold them until the person asks."
	if len(allowed.listed) > 0 {
		create += " The one exception is a page's scripts, stylesheets, and fonts, which may come from " + strings.Join(allowed.listed, ", ") +
			" and load only once the person runs the page, so the page should still read well without them; its images and data still belong inside the file."
	}
	return Type{Media: "text/html", Suffix: ".html", Create: create, Check: outsideCheck(false, allowed)}, nil
}

// XHTML returns the type of an HTML page written as XML, application/xhtml+xml, named .xhtml. It takes the
// libraries that HTML does, and its check and its Create follow the same rules.
func XHTML(libraries []string) (Type, error) {
	allowed, err := newLibraries(libraries)
	if err != nil {
		return Type{}, err
	}
	create := "An HTML page written as XML" + standsAlone + " Make it useful before its scripts run."
	if len(allowed.listed) > 0 {
		create += " Only its scripts, stylesheets, and fonts may come from " + strings.Join(allowed.listed, ", ") +
			", and they load only once the person runs the page."
	}
	return Type{Media: "application/xhtml+xml", Suffix: ".xhtml", Create: create, Check: outsideCheck(true, allowed)}, nil
}

// SVG returns the type of an SVG drawing, image/svg+xml, named .svg. Its check is that of HTML with no library,
// since a drawing isn't a page that runs, and its Create says that it holds everything it needs. It has no Show.
func SVG() Type {
	return Type{Media: "image/svg+xml", Suffix: ".svg", Create: "An SVG" + standsAlone, Check: outsideCheck(true, libraries{})}
}

func outsideCheck(xml bool, allowed libraries) func([]byte) (string, error) {
	return func(data []byte) (string, error) { return outsideNote(data, xml, allowed), nil }
}

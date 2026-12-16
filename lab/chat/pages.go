package chat

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/standards-lab/go-web-sdk"
)

const (
	pageLimit   = 500_000
	pagesAtOnce = 2
	pageType    = "text/html; charset=utf-8"
	pageFault   = "Something went wrong while the page was made. The file itself is unharmed."
)

// PageError is why an artifact's file couldn't be made into a page.
type PageError struct {
	// Reason says why in words for a person, on one line.
	Reason string
	// Fault is true when the making itself went wrong, and false when the file is why.
	Fault bool
}

func (e *PageError) Error() string { return "chat: the artifact can't be shown as a page: " + e.Reason }

// Page makes the page that shows the artifact at index of those the output that entry holds came with, on any
// branch of the session with id, with the Show of its type in Types. The page is made on every call and kept
// nowhere, so a Show that draws better reaches the files saved before it. The File is named for the artifact,
// with .html after its name.
//
// It is refused as [Service.Artifact] is, and with ErrNoPage when the file's type isn't registered or has no
// Show. It fails with a [PageError] when Show refuses the file, when the file is over 500 kB, which is then not
// read, when the page made is over 500 kB, and when Show panics or makes nothing. A panic is logged to Logger
// with its stack, and its text isn't in the error.
//
// Two pages are made at once, over all the sessions, and another call waits until one is done or ctx ends. A Show
// that has started runs to its end, and no session waits for it.
func (s *Service) Page(ctx context.Context, id, entry string, index int) (File, error) {
	f, err := s.Artifact(ctx, id, entry, index)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = f.Body.Close() }()
	typ, _ := s.Types.Match(f.Type)
	if typ.Show == nil {
		return File{}, ErrNoPage
	}
	if f.Size > pageLimit {
		return File{}, tooLarge("file", f.Size)
	}
	select {
	case s.pages <- struct{}{}:
		defer func() { <-s.pages }()
	case <-ctx.Done():
		return File{}, fmt.Errorf("chat: waiting to make a page: %w", ctx.Err())
	}
	data, err := io.ReadAll(f.Body)
	if err != nil {
		return File{}, fmt.Errorf("chat: reading an artifact: %w", err)
	}
	page, err := s.show(typ.Show, data, "session", id, "entry", entry, "index", index)
	if err != nil {
		return File{}, err
	}
	if len(page) > pageLimit {
		return File{}, tooLarge("page", int64(len(page)))
	}
	return File{Name: f.Name + ".html", Type: pageType, Size: int64(len(page)), Body: whole{bytes.NewReader(page)}}, nil
}

func tooLarge(what string, size int64) error {
	return &PageError{Reason: fmt.Sprintf("The %s is too large to show: it is %d bytes, more than %d (500 kB).", what, size, pageLimit)}
}

func (s *Service) show(show func([]byte) ([]byte, error), data []byte, which ...any) (page []byte, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			s.logPanic("chat: making a page panicked", cause, which...)
			page, err = nil, &PageError{Reason: pageFault, Fault: true}
		}
	}()
	page, err = show(data)
	if err != nil {
		return nil, &PageError{Reason: sentence(err.Error(), pageFault)}
	}
	if len(page) == 0 {
		return nil, &PageError{Reason: pageFault, Fault: true}
	}
	return page, nil
}

func (s *Service) logPanic(what string, cause any, which ...any) {
	if s.Logger != nil {
		s.Logger.With(which...).Error(what, "panic", cause, "stack", string(debug.Stack()))
	}
}

func sentence(text, otherwise string) string {
	text = strings.Join(strings.Fields(text), " ")
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return otherwise
	}
	text = string(unicode.ToUpper(first)) + text[size:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}

func sendPage(w http.ResponseWriter, r *http.Request, f File) error {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", sandbox+filePolicy)
	h.Set("Content-Disposition", web.Attachment(f.Name))
	return web.WriteObject(w, r, web.Object{ContentType: f.Type, Size: f.Size},
		func() (io.ReadCloser, error) { return f.Body, nil })
}

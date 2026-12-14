package session_test

import (
	"reflect"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func TestMediaNumbersEachKindInTheBranchsOrder(t *testing.T) {
	image := func(name string) protocol.InputImage {
		return protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte(name))}
	}
	clip := func(name string) protocol.InputAudio {
		return protocol.InputAudio{Data: []byte(name), Format: protocol.AudioFormatWAV}
	}
	message := func(parts ...protocol.ContentPart) session.Item {
		return session.Item{Item: protocol.Message{Role: protocol.RoleUser, Content: parts}}
	}
	text := protocol.InputText{Text: "text"}
	s := create(t, inMemory())
	if got := session.Media(s.Branch()); len(got) != 0 {
		t.Errorf("an empty branch holds %+v, want no media", got)
	}
	first := add(t, s, session.Begin{}, message(text, image("a"), clip("a"), image("b")))[1]
	out := add(t, s,
		session.Item{Item: protocol.FunctionCall{CallID: "c1", Name: "view", Arguments: `{}`}},
		session.Item{Item: protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{image("c"), text, clip("b")}}},
	)[1]
	last := add(t, s, session.Response{Call: 1}, message(clip("c"), image("a")))[1]
	shared := []session.Medium{
		{Part: image("a"), Number: 1, Entry: first.ID, Index: 1},
		{Part: clip("a"), Number: 1, Entry: first.ID, Index: 2},
		{Part: image("b"), Number: 2, Entry: first.ID, Index: 3},
		{Part: image("c"), Number: 3, Entry: out.ID, Index: 0},
		{Part: clip("b"), Number: 2, Entry: out.ID, Index: 2},
	}
	check := func(what string, s *session.Session, more ...session.Medium) {
		t.Helper()
		got := session.Media(s.Branch())
		for i, m := range got {
			whole, err := s.Part(t.Context(), m.Entry, m.Index)
			if err != nil {
				t.Fatal(err)
			}
			got[i].Part = whole
		}
		if want := append(shared[:len(shared):len(shared)], more...); !reflect.DeepEqual(got, want) {
			t.Errorf("%s holds %+v, want %+v", what, got, want)
		}
	}
	check("the branch", s, session.Medium{Part: clip("c"), Number: 3, Entry: last.ID}, session.Medium{Part: image("a"), Number: 4, Entry: last.ID, Index: 1})

	forked, err := s.Fork(t.Context(), inMemory(), out.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("a fork", forked)

	move(t, s, out.ID)
	other := add(t, s, message(image("d")))[0]
	check("another branch", s, session.Medium{Part: image("d"), Number: 4, Entry: other.ID})
}

func TestImageDataIsTheCheckOfAnImagesDataURL(t *testing.T) {
	cases := map[string]struct {
		url, mediaType, data, err string
	}{
		"an image":               {url: protocol.DataURL("image/png", []byte("a picture")), mediaType: "image/png", data: "a picture"},
		"any type with a slash":  {url: protocol.DataURL("text/plain", []byte("words")), mediaType: "text/plain", data: "words"},
		"a type with parameters": {url: "data:image/png;name=a;base64,YQ==", mediaType: "image/png;name=a", data: "a"},
		"a scheme in capitals":   {url: "DATA:image/png;base64,YQ==", mediaType: "image/png", data: "a"},
		"data broken by a line":  {url: "data:image/png;base64,YW\nJj", mediaType: "image/png", data: "abc"},
		"nothing":                {url: "", err: "isn't base64 with a media type"},
		"an http URL":            {url: "https://example.com/a.png", err: "isn't base64 with a media type"},
		"data not in base64":     {url: "data:image/png,plain", err: "isn't base64 with a media type"},
		"no type":                {url: "data:;base64,YQ==", err: "isn't base64 with a media type"},
		"a type of one word":     {url: "data:image;base64,YQ==", err: "isn't base64 with a media type"},
		"data that isn't base64": {url: "data:image/png;base64,***", mediaType: "image/png", err: "holds no valid base64 data"},
		"no data":                {url: "data:image/png;base64,", mediaType: "image/png", err: "holds no data"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			mediaType, data, err := session.ImageData(c.url)
			if mediaType != c.mediaType || string(data) != c.data {
				t.Errorf("ImageData(%q) = %q and %q, want %q and %q", c.url, mediaType, data, c.mediaType, c.data)
			}
			if c.err == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			refused(t, "ImageData", err, nil, c.err)
		})
	}
}

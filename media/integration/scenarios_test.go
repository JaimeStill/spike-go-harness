//go:build integration

package integration_test

import (
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/internal/wordimage"
)

const (
	fileName = "word.png"
	code     = "7429"
)

var drawn = []string{"PLANET", "BRIDGE", "WALRUS", "COMET", "FOSSIL"}

func draw(t *testing.T, word string) []byte {
	t.Helper()
	image, err := wordimage.PNG(word)
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func text(s string) protocol.ContentPart { return protocol.InputText{Text: s} }

func picture(image []byte) protocol.ContentPart {
	return protocol.InputImage{ImageURL: protocol.DataURL("image/png", image)}
}

func clip(wav []byte) protocol.ContentPart {
	return protocol.InputAudio{Data: wav, Format: protocol.AudioFormatWAV}
}

func names(answer, word string) bool { return strings.Contains(strings.ToUpper(answer), word) }

func TestAWordInAnImage(t *testing.T) {
	play(t, "media-attached-word", live.Vision, func(t *testing.T, run int) task {
		word := drawn[run-1]
		image := draw(t, word)
		return task{
			message: []protocol.ContentPart{text("This image shows one word. What is it?"), picture(image)},
			right:   func(o outcome) bool { return names(o.text, word) },
			noted:   "the vision model's reply named the word",
			notes:   func(o outcome) bool { return len(o.handed) == 1 && names(o.handed[0].output, word) },
			script:  script{images: map[string]string{word: string(image)}},
		}
	})
}

func TestAWordInAFile(t *testing.T) {
	play(t, "media-file-word", live.Vision, func(t *testing.T, run int) task {
		word := drawn[run-1]
		image := draw(t, word)
		return task{
			message: []protocol.ContentPart{text("word.png is an image of one word. Look at it with fs_view, and say what the word is.")},
			file:    image,
			right:   func(o outcome) bool { return names(o.text, word) },
			noted:   "the vision model's reply named the word",
			notes:   func(o outcome) bool { return len(o.handed) > 0 && names(o.handed[0].output, word) },
			script:  script{images: map[string]string{word: string(image)}},
		}
	})
}

func TestTheRightOfTwoImages(t *testing.T) {
	play(t, "media-right-image", live.Vision, func(t *testing.T, run int) task {
		words := []string{drawn[run-1], drawn[run%len(drawn)]}
		images := [][]byte{draw(t, words[0]), draw(t, words[1])}
		asked := run % 2
		ordinal := []string{"first", "second"}[asked]
		return task{
			message: []protocol.ContentPart{
				text("Each of these two images shows one word. What word does the " + ordinal + " image show? Name that word alone."),
				picture(images[0]), picture(images[1]),
			},
			right: func(o outcome) bool { return names(o.text, words[asked]) && !names(o.text, words[1-asked]) },
			noted: "the vision model's replies each named their image's word",
			notes: func(o outcome) bool {
				return len(o.handed) == 2 && names(o.handed[0].output, words[0]) && names(o.handed[1].output, words[1])
			},
			script: script{images: map[string]string{words[0]: string(images[0]), words[1]: string(images[1])}, asked: asked},
		}
	})
}

func TestAShortClip(t *testing.T) {
	wav := testdata(t, "github.com/standards-lab/go-ai", "integration/testdata/phrase.wav")
	play(t, "media-short-clip", live.Audio, func(*testing.T, int) task {
		return task{
			message: []protocol.ContentPart{text("What access code does the speaker in this clip give?"), clip(wav)},
			right:   func(o outcome) bool { return digitsOf(o.text) == code },
			noted:   "the transcript gave the code",
			notes:   func(o outcome) bool { return len(o.handed) == 1 && digitsOf(o.handed[0].output) == code },
			script:  script{hears: func([]byte) string { return "The access code is " + code + "." }},
		}
	})
}

type recording struct {
	Duration int `json:"duration_ms"`
	Gaps     []struct {
		Start int `json:"start_ms"`
		End   int `json:"end_ms"`
	} `json:"gaps"`
	Transcript []string `json:"transcript"`
}

func TestALongClip(t *testing.T) {
	const docproc, dir = "github.com/standards-lab/docproc", "audio/test/testdata/"
	wav := testdata(t, docproc, dir+"speech-noise.wav")
	var truth recording
	if err := json.Unmarshal(testdata(t, docproc, dir+"speech-levels.truth.json"), &truth); err != nil {
		t.Fatal(err)
	}
	reference := wordsOf(strings.Join(truth.Transcript, " "))
	play(t, "media-long-clip", live.Audio, func(t *testing.T, _ int) task {
		return task{
			message: []protocol.ContentPart{text("Who walks the floor in this clip, and what is he arranging as he walks?"), clip(wav)},
			right: func(o outcome) bool {
				if len(o.handed) != 1 {
					return false
				}
				heard := wordsOf(o.handed[0].output)
				wrong := wordErrors(heard, reference)
				t.Logf("transcript: %d of the reference's %d words are wrong, %.1f%%, in %d words", wrong, len(reference),
					100*float64(wrong)/float64(len(reference)), len(heard))
				return 10*wrong <= len(reference)
			},
			noted:  "the answer named Hurstwood",
			notes:  func(o outcome) bool { return names(o.text, "HURSTWOOD") },
			script: script{hears: truth.reader(wav), says: "Hurstwood walks the floor, arranging the chief points of his situation."},
		}
	})
}

func testdata(t *testing.T, module, name string) []byte {
	t.Helper()
	list := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", module)
	list.Dir, list.Env = "..", append(os.Environ(), "GOWORK=off")
	dir, err := list.Output()
	if err != nil {
		t.Fatalf("find %s's directory: %v", module, err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

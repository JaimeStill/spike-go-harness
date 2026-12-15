package session

import "github.com/standards-lab/go-ai/protocol"

// Medium is one image or audio clip of a branch, as Media numbers it.
type Medium struct {
	// Part is the medium: a protocol.InputImage or a protocol.InputAudio, by value, as its entry holds it,
	// so without its bytes when the entry's Item has a Blob for it. Session.Part returns it whole.
	Part protocol.ContentPart
	// Number is the medium's number among the branch's media of its kind, from 1.
	Number int
	// Entry is the ID of the entry whose Item holds the medium.
	Entry string
	// Index is the medium's index in its message's Content or its function call output's OutputParts.
	Index int
}

// Media returns the images and audio clips that branch holds, in its order, each with its number:
// every protocol.InputImage and protocol.InputAudio part in the messages and function call outputs
// of a whole branch, as Session.Branch returns it. Images and clips are counted apart, each from 1,
// and each is counted whether or not a model was sent it. So "image 2" and "clip 1" name the
// same part for as long as its branch goes on, since an append changes no number, and on a fork
// that copies its entry. Entries that aren't items change no number either, and may be left out.
//
// A Medium's Part shares its memory with branch.
func Media(branch []Entry) []Medium {
	var media []Medium
	images, clips := 0, 0
	for _, e := range branch {
		stored, _ := e.Data.(Item)
		for i, part := range partsOf(stored.Item) {
			switch part.(type) {
			case protocol.InputImage:
				images++
				media = append(media, Medium{Part: part, Number: images, Entry: e.ID, Index: i})
			case protocol.InputAudio:
				clips++
				media = append(media, Medium{Part: part, Number: clips, Entry: e.ID, Index: i})
			}
		}
	}
	return media
}

func partsOf(item protocol.Item) []protocol.ContentPart {
	switch item := item.(type) {
	case protocol.Message:
		return item.Content
	case protocol.FunctionCallOutput:
		return item.OutputParts
	}
	return nil
}

package chat

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const (
	mostText       = 64 << 10
	mostMedia      = 4
	mostImageBytes = 5 << 20
	mostClip       = 5 * time.Minute
	mostClipBytes  = int(mostClip/time.Second) * sampleRate * sampleBytes
	dataURLHead    = 64
	escapedByte    = 6
	notBase64      = "holds no valid base64 data"

	clipHead    = "data:audio/wav;base64,"
	wavHead     = 44
	wavAfter    = 8
	formatPCM   = 1
	sampleRate  = 16000
	sampleBytes = 2
)

var (
	imageTypes   = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
	messageLimit = int64(escapedByte*mostText + mostMedia*(dataURLHead+base64.StdEncoding.EncodedLen(max(mostImageBytes, wavHead+mostClipBytes))))
	clipFormat   = wavFormat{
		Size: 16, Encoding: formatPCM, Channels: 1, Rate: sampleRate,
		ByteRate: sampleRate * sampleBytes, Frame: sampleBytes, Bits: 8 * sampleBytes,
	}
)

type wavFormat struct {
	Size     uint32
	Encoding uint16
	Channels uint16
	Rate     uint32
	ByteRate uint32
	Frame    uint16
	Bits     uint16
}

type wavHeader struct {
	RIFF   [4]byte
	Size   uint32
	WAVE   [4]byte
	Fmt    [4]byte
	Format wavFormat
	Data   [4]byte
	Held   uint32
}

func checkMessage(m Message) error {
	media := len(m.Images) + len(m.Clips)
	switch {
	case strings.TrimSpace(m.Text) == "":
		return ErrEmpty
	case len(m.Text) > mostText:
		return ErrTooLong
	case media > mostMedia:
		return fmt.Errorf("%w: it has %d, more than %d", ErrMedia, media, mostMedia)
	}
	for i, url := range m.Images {
		if why := checkImage(url); why != "" {
			return fmt.Errorf("%w: image %d %s", ErrMedia, i+1, why)
		}
	}
	for i, url := range m.Clips {
		if why := checkClip(url); why != "" {
			return fmt.Errorf("%w: clip %d %s", ErrMedia, i+1, why)
		}
	}
	return nil
}

func checkImage(url string) string {
	mediaType, data, err := session.ImageData(url)
	switch {
	case !slices.Contains(imageTypes, mediaType):
		return "isn't a base64 data URL of a PNG, JPEG, GIF, or WebP image"
	case err != nil || strings.ContainsAny(url, "\r\n"):
		return notBase64
	case len(data) > mostImageBytes:
		return "is larger than 5 MiB"
	case http.DetectContentType(data) != mediaType:
		return "is named " + mediaType + ", but its bytes aren't"
	}
	return ""
}

func checkClip(url string) string {
	encoded, isWAV := strings.CutPrefix(url, clipHead)
	if !isWAV {
		return "isn't a base64 data URL of audio/wav"
	}
	data, why := decodeMedia(encoded)
	if why != "" {
		return why
	}
	var h wavHeader
	_, err := binary.Decode(data, binary.LittleEndian, &h)
	switch {
	case err != nil || string(h.RIFF[:]) != "RIFF" || string(h.WAVE[:]) != "WAVE":
		return "isn't a WAV file"
	case string(h.Fmt[:]) != "fmt " || h.Format.Size != clipFormat.Size || string(h.Data[:]) != "data":
		return "doesn't have a plain 44-byte WAV header"
	case h.Format != clipFormat:
		return "isn't 16 kHz mono 16-bit PCM"
	case int64(h.Size) != int64(len(data)-wavAfter), int64(h.Held) != int64(len(data)-wavHead), h.Held%sampleBytes != 0:
		return "doesn't hold the samples its header gives"
	case h.Held == 0:
		return "holds no sound"
	case h.Held > uint32(mostClipBytes):
		return "is longer than 5 minutes"
	}
	return ""
}

func decodeMedia(encoded string) (data []byte, why string) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || strings.ContainsAny(encoded, "\r\n") {
		return nil, notBase64
	}
	return data, ""
}

func userMessage(m Message) protocol.Item {
	content := []protocol.ContentPart{protocol.InputText{Text: m.Text}}
	for _, url := range m.Images {
		content = append(content, protocol.InputImage{ImageURL: url})
	}
	for _, url := range m.Clips {
		data, _ := decodeMedia(strings.TrimPrefix(url, clipHead))
		content = append(content, protocol.InputAudio{Data: data, Format: protocol.AudioFormatWAV})
	}
	return protocol.Message{Role: protocol.RoleUser, Content: content}
}

func userMessages(ms []Message) []protocol.Item {
	items := make([]protocol.Item, 0, len(ms))
	for _, m := range ms {
		items = append(items, userMessage(m))
	}
	return items
}

func loadMedia(ctx context.Context, sess *session.Session, entries []session.Entry) error {
	var missing error
	for _, e := range entries {
		data, _ := e.Data.(session.Item)
		var parts []protocol.ContentPart
		switch item := data.Item.(type) {
		case protocol.Message:
			parts = item.Content
		case protocol.FunctionCallOutput:
			parts = item.OutputParts
		}
		for _, b := range data.Blobs {
			whole, err := sess.Part(ctx, e.ID, b.Part)
			if err != nil {
				err = fmt.Errorf("chat: loading an image or a clip: %w", err)
			}
			if errors.Is(err, session.ErrMissingBytes) {
				missing = errors.Join(missing, err)
				continue
			}
			if err != nil {
				return err
			}
			parts[b.Part] = whole
		}
	}
	return missing
}

func editedMessage(m protocol.Message, text string) protocol.Item {
	content := []protocol.ContentPart{protocol.InputText{Text: text}}
	for _, p := range m.Content {
		switch p.(type) {
		case protocol.InputImage, protocol.InputAudio:
			content = append(content, p)
		}
	}
	return protocol.Message{Role: protocol.RoleUser, Content: content}
}

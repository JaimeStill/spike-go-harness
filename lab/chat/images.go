package chat

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"
)

const (
	mostText       = 64 << 10
	mostImages     = 4
	mostImageBytes = 5 << 20
	dataURLHead    = 64
)

var (
	imageTypes   = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
	messageLimit = int64(bodyLimit + mostImages*(dataURLHead+base64.StdEncoding.EncodedLen(mostImageBytes)))
)

func checkMessage(m Message) error {
	switch {
	case strings.TrimSpace(m.Text) == "":
		return ErrEmpty
	case len(m.Text) > mostText:
		return ErrTooLong
	case len(m.Images) > mostImages:
		return fmt.Errorf("%w: it has %d, more than %d", ErrImages, len(m.Images), mostImages)
	}
	for i, url := range m.Images {
		if why := checkImage(url); why != "" {
			return fmt.Errorf("%w: image %d %s", ErrImages, i+1, why)
		}
	}
	return nil
}

func checkImage(url string) string {
	head, encoded, isBase64 := strings.Cut(url, ";base64,")
	mediaType, isData := strings.CutPrefix(head, "data:")
	if !isData || !isBase64 || !slices.Contains(imageTypes, mediaType) {
		return "isn't a base64 data URL of a PNG, JPEG, GIF, or WebP image"
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(mostImageBytes) {
		return "is larger than 5 MiB"
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || strings.ContainsAny(encoded, "\r\n") {
		return "holds no valid base64 data"
	}
	if len(data) > mostImageBytes {
		return "is larger than 5 MiB"
	}
	if http.DetectContentType(data) != mediaType {
		return "is named " + mediaType + ", but its bytes aren't"
	}
	return ""
}

func userMessage(m Message) protocol.Item {
	content := []protocol.ContentPart{protocol.InputText{Text: m.Text}}
	for _, url := range m.Images {
		content = append(content, protocol.InputImage{ImageURL: url})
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

func editedMessage(m protocol.Message, text string) protocol.Item {
	content := []protocol.ContentPart{protocol.InputText{Text: text}}
	for _, p := range m.Content {
		if img, ok := p.(protocol.InputImage); ok {
			content = append(content, img)
		}
	}
	return protocol.Message{Role: protocol.RoleUser, Content: content}
}

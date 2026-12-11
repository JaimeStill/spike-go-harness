package agent

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const (
	imageWithheld = "[image not sent: this model cannot receive images]"
	imageMoved    = "[image %d: sent in a user message after the tool outputs]"
)

var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func checkImage(img protocol.InputImage) string {
	rest, isData := strings.CutPrefix(img.ImageURL, "data:")
	mediaType, data, isBase64 := strings.Cut(rest, ";base64,")
	if !isData || !isBase64 || !slices.Contains(imageTypes, mediaType) {
		return "that isn't a base64 data URL of " + strings.Join(imageTypes[:len(imageTypes)-1], ", ") + ", or " + imageTypes[len(imageTypes)-1]
	}
	if _, err := base64.StdEncoding.DecodeString(data); err != nil || data == "" {
		return "whose data URL holds no valid base64 data"
	}
	switch img.Detail {
	case "", protocol.ImageDetailAuto, protocol.ImageDetailLow, protocol.ImageDetailHigh:
		return ""
	}
	return fmt.Sprintf("with detail %q, not auto, low, or high", img.Detail)
}

func sendable(items []protocol.Item, images bool) []protocol.Item {
	sent := make([]protocol.Item, 0, len(items))
	names := map[string]string{}
	var moved []protocol.ContentPart
	flush := func() {
		if len(moved) > 0 {
			sent = append(sent, protocol.Message{Role: protocol.RoleUser, Content: moved})
			moved = nil
		}
	}
	for _, item := range items {
		if _, ok := item.(protocol.FunctionCallOutput); !ok {
			flush()
		}
		switch item := item.(type) {
		case protocol.FunctionCall:
			names[item.CallID] = item.Name
			item.Arguments = wrapArguments(item.Arguments)
			sent = append(sent, item)
		case protocol.FunctionCallOutput:
			out, imgs := sendOutput(item, images)
			sent = append(sent, out)
			moved = append(moved, introduce(names[item.CallID], item.CallID, imgs)...)
		case protocol.Message:
			if !images {
				item.Content = withholdImages(item.Content)
			}
			sent = append(sent, item)
		default:
			sent = append(sent, item)
		}
	}
	flush()
	return sent
}

func sendOutput(out protocol.FunctionCallOutput, images bool) (protocol.FunctionCallOutput, []protocol.InputImage) {
	if !joinable(out) {
		return out, nil
	}
	var texts []string
	var imgs []protocol.InputImage
	for _, part := range out.OutputParts {
		switch part := part.(type) {
		case protocol.InputText:
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		case protocol.InputImage:
			if !images {
				texts = append(texts, imageWithheld)
				continue
			}
			imgs = append(imgs, part)
			texts = append(texts, fmt.Sprintf(imageMoved, len(imgs)))
		}
	}
	out.Output, out.OutputParts = strings.Join(texts, "\n"), nil
	return out, imgs
}

func joinable(out protocol.FunctionCallOutput) bool {
	return out.Output == "" && !slices.ContainsFunc(out.OutputParts, func(part protocol.ContentPart) bool {
		switch part.(type) {
		case protocol.InputText, protocol.InputImage:
			return false
		}
		return true
	})
}

func introduce(name, callID string, imgs []protocol.InputImage) []protocol.ContentPart {
	var parts []protocol.ContentPart
	for i, img := range imgs {
		intro := fmt.Sprintf("Image %d from tool %s, call %s:", i+1, name, callID)
		if name == "" {
			intro = fmt.Sprintf("Image %d from call %s:", i+1, callID)
		}
		parts = append(parts, protocol.InputText{Text: intro}, img)
	}
	return parts
}

func withholdImages(parts []protocol.ContentPart) []protocol.ContentPart {
	held := slices.Clone(parts)
	for i, part := range held {
		if _, ok := part.(protocol.InputImage); ok {
			held[i] = protocol.InputText{Text: imageWithheld}
		}
	}
	return held
}

func withheldIn(item protocol.Item) int {
	switch item := item.(type) {
	case protocol.Message:
		return countImages(item.Content)
	case protocol.FunctionCallOutput:
		if joinable(item) {
			return countImages(item.OutputParts)
		}
	}
	return 0
}

func countImages(parts []protocol.ContentPart) int {
	n := 0
	for _, part := range parts {
		if _, ok := part.(protocol.InputImage); ok {
			n++
		}
	}
	return n
}

func (c *cycle) withhold(ctx context.Context, call int) error {
	if c.agent.Images || !slices.ContainsFunc(c.items, func(item protocol.Item) bool { return withheldIn(item) > 0 }) {
		return nil
	}
	var held []Withheld
	for _, e := range c.in.Session.Branch() {
		if item, ok := e.Data.(session.Item); ok {
			if n := withheldIn(item.Item); n > 0 {
				held = append(held, Withheld{Entry: e.ID, Images: n})
			}
		}
	}
	if err := c.stream.emit(ctx, ImagesWithheld{Call: call, Entries: held}); err != nil {
		return fmt.Errorf("agent: yield model call %d's withheld images: %w", call, err)
	}
	return nil
}

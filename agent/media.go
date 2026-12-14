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
	imageWithheld = "[image %d not sent: this model cannot receive images]"
	clipWithheld  = "[clip %d not sent: this model cannot receive audio]"
	imageMoved    = "[image %d: sent in a user message after the tool outputs]"
	imageRefused  = "that isn't a base64 data URL of image/png, image/jpeg, image/gif, or image/webp"
)

var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func checkImage(img protocol.InputImage) string {
	rest, isData := strings.CutPrefix(img.ImageURL, "data:")
	mediaType, data, isBase64 := strings.Cut(rest, ";base64,")
	if !isData || !isBase64 || !slices.Contains(imageTypes, mediaType) {
		return imageRefused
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

type place struct {
	entry string
	index int
}

func (c *cycle) sendable(ctx context.Context, entries []session.Entry) ([]protocol.Item, error) {
	notes := map[place]string{}
	for _, m := range c.withheld() {
		notes[place{m.Entry, m.Index}] = note(m)
	}
	sent := make([]protocol.Item, 0, len(entries))
	names := map[string]string{}
	var moved []protocol.ContentPart
	flush := func() {
		if len(moved) > 0 {
			sent = append(sent, protocol.Message{Role: protocol.RoleUser, Content: moved})
			moved = nil
		}
	}
	for _, e := range entries {
		item := e.Data.(session.Item).Clone().Item
		if _, ok := item.(protocol.FunctionCallOutput); !ok {
			flush()
		}
		switch item := item.(type) {
		case protocol.FunctionCall:
			names[item.CallID] = item.Name
			item.Arguments = wrapArguments(item.Arguments)
			sent = append(sent, item)
		case protocol.FunctionCallOutput:
			replaceWithheld(item.OutputParts, e.ID, notes)
			if err := c.fill(ctx, item.OutputParts, e.ID); err != nil {
				return nil, err
			}
			out, imgs := sendOutput(item)
			sent = append(sent, out)
			moved = append(moved, introduce(names[item.CallID], item.CallID, imgs)...)
		case protocol.Message:
			replaceWithheld(item.Content, e.ID, notes)
			if err := c.fill(ctx, item.Content, e.ID); err != nil {
				return nil, err
			}
			sent = append(sent, item)
		default:
			sent = append(sent, item)
		}
	}
	flush()
	return sent, nil
}

func (c *cycle) fill(ctx context.Context, parts []protocol.ContentPart, entry string) error {
	for i, part := range parts {
		switch part.(type) {
		case protocol.InputImage, protocol.InputAudio:
			whole, err := c.in.Session.Part(ctx, entry, i)
			if err != nil {
				return err
			}
			parts[i] = whole
		}
	}
	return nil
}

func replaceWithheld(parts []protocol.ContentPart, entry string, notes map[place]string) {
	for i := range parts {
		if text, ok := notes[place{entry, i}]; ok {
			parts[i] = protocol.InputText{Text: text}
		}
	}
}

func sendOutput(out protocol.FunctionCallOutput) (protocol.FunctionCallOutput, []protocol.InputImage) {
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

func (c *cycle) withheld() []session.Medium {
	asIs := map[string]bool{}
	for _, e := range c.items {
		out, ok := e.Data.(session.Item).Item.(protocol.FunctionCallOutput)
		asIs[e.ID] = ok && !joinable(out)
	}
	return slices.DeleteFunc(session.Media(c.items), func(m session.Medium) bool {
		return asIs[m.Entry] || c.takes(m.Part)
	})
}

func (c *cycle) takes(part protocol.ContentPart) bool {
	if _, ok := part.(protocol.InputAudio); ok {
		return c.agent.Audio
	}
	return c.agent.Images
}

func note(m session.Medium) string {
	if _, ok := m.Part.(protocol.InputAudio); ok {
		return fmt.Sprintf(clipWithheld, m.Number)
	}
	return fmt.Sprintf(imageWithheld, m.Number)
}

func (c *cycle) withhold(ctx context.Context, call int) error {
	var held []Withheld
	for _, m := range c.withheld() {
		if n := len(held); n == 0 || held[n-1].Entry != m.Entry {
			held = append(held, Withheld{Entry: m.Entry})
		}
		last := &held[len(held)-1]
		if _, ok := m.Part.(protocol.InputAudio); ok {
			last.Clips++
		} else {
			last.Images++
		}
	}
	if len(held) == 0 {
		return nil
	}
	if err := c.stream.emit(ctx, MediaWithheld{Call: call, Entries: held}); err != nil {
		return fmt.Errorf("agent: yield model call %d's withheld media: %w", call, err)
	}
	return nil
}

package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const (
	imageMoved   = "[image %d: sent in a user message after the tool outputs]"
	imageRefused = "that isn't a base64 data URL of image/png, image/jpeg, image/gif, or image/webp"
)

type notes struct {
	withheld, missing string
}

var (
	imageNotes = notes{
		withheld: "[image %d not sent: this model cannot receive images]",
		missing:  "[image %d not sent: its file is missing]",
	}
	clipNotes = notes{
		withheld: "[clip %d not sent: this model cannot receive audio]",
		missing:  "[clip %d not sent: its file is missing]",
	}
)

var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func checkImage(img protocol.InputImage) string {
	mediaType, _, err := session.ImageData(img.ImageURL)
	if !slices.Contains(imageTypes, mediaType) {
		return imageRefused
	}
	if err != nil {
		return "whose data URL holds no valid base64 data"
	}
	switch img.Detail {
	case "", protocol.ImageDetailAuto, protocol.ImageDetailLow, protocol.ImageDetailHigh:
		return ""
	}
	return fmt.Sprintf("with detail %q, not auto, low, or high", img.Detail)
}

func (c *cycle) sendable(ctx context.Context, entries []session.Entry) ([]protocol.Item, error) {
	numbers := map[string]map[int]int{}
	for _, m := range session.Media(c.branch) {
		if numbers[m.Entry] == nil {
			numbers[m.Entry] = map[int]int{}
		}
		numbers[m.Entry][m.Index] = m.Number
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
			joins := joinable(item)
			held, err := c.fill(ctx, item.OutputParts, e.ID, numbers[e.ID], !joins)
			if err != nil {
				return nil, err
			}
			if joins {
				var onBranch map[int]int
				if held.MissingImages > 0 {
					onBranch = numbers[e.ID]
				}
				var imgs []movedImage
				item, imgs = joinOutput(item, onBranch)
				moved = append(moved, introduce(names[item.CallID], item.CallID, imgs)...)
			}
			sent = append(sent, item)
		case protocol.Message:
			if _, err := c.fill(ctx, item.Content, e.ID, numbers[e.ID], false); err != nil {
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

func (c *cycle) fill(ctx context.Context, parts []protocol.ContentPart, entry string, numbers map[int]int, asIs bool) (Withheld, error) {
	held := Withheld{Entry: entry}
	for i, part := range parts {
		number, isMedium := numbers[i]
		if !isMedium {
			continue
		}
		say, takes, withheld, missing := imageNotes, c.agent.Images, &held.Images, &held.MissingImages
		if _, isClip := part.(protocol.InputAudio); isClip {
			say, takes, withheld, missing = clipNotes, c.agent.Audio, &held.Clips, &held.MissingClips
		}
		if !takes && !asIs {
			*withheld++
			parts[i] = protocol.InputText{Text: fmt.Sprintf(say.withheld, number)}
			continue
		}
		whole, err := c.in.Session.Part(ctx, entry, i)
		if errors.Is(err, session.ErrMissingBytes) {
			*missing++
			whole, err = protocol.InputText{Text: fmt.Sprintf(say.missing, number)}, nil
		}
		if err != nil {
			return Withheld{}, err
		}
		parts[i] = whole
	}
	if held != (Withheld{Entry: entry}) {
		c.held = append(c.held, held)
	}
	return held, nil
}

type movedImage struct {
	protocol.InputImage
	number int
}

func joinOutput(out protocol.FunctionCallOutput, numbers map[int]int) (protocol.FunctionCallOutput, []movedImage) {
	var texts []string
	var imgs []movedImage
	for i, part := range out.OutputParts {
		switch part := part.(type) {
		case protocol.InputText:
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		case protocol.InputImage:
			number, onBranch := numbers[i]
			if !onBranch {
				number = len(imgs) + 1
			}
			imgs = append(imgs, movedImage{part, number})
			texts = append(texts, fmt.Sprintf(imageMoved, number))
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

func introduce(name, callID string, imgs []movedImage) []protocol.ContentPart {
	var parts []protocol.ContentPart
	for _, img := range imgs {
		intro := fmt.Sprintf("Image %d from tool %s, call %s:", img.number, name, callID)
		if name == "" {
			intro = fmt.Sprintf("Image %d from call %s:", img.number, callID)
		}
		parts = append(parts, protocol.InputText{Text: intro}, img.InputImage)
	}
	return parts
}

func (c *cycle) withhold(ctx context.Context, call int) error {
	if len(c.held) == 0 {
		return nil
	}
	if err := c.stream.emit(ctx, MediaWithheld{Call: call, Entries: c.held}); err != nil {
		return fmt.Errorf("agent: yield model call %d's withheld media: %w", call, err)
	}
	return nil
}

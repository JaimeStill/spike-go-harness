package media

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	describeImage = "describe_image"

	mostText = 4000

	describe = "Describe this image in detail for someone who can't see it, and transcribe all of its text exactly."
	serving  = "\n\nGive the most detail on what this message from the person asks about:\n\n"
	textCut  = "\n[the rest of the message is cut]"
)

type imageArguments struct {
	Image    int    `json:"image"`
	Question string `json:"question"`
}

func (a imageArguments) check() error {
	if a.Image < 1 {
		return errors.New("image must be an image's number, from 1")
	}
	if strings.TrimSpace(a.Question) == "" {
		return errors.New("question is missing")
	}
	if n := utf8.RuneCountInString(a.Question); n > mostText {
		return fmt.Errorf("question has %d characters; ask one of at most %d", n, mostText)
	}
	return nil
}

type unseen struct {
	session.Medium
	person string
}

func undescribed(branch []session.Entry) []unseen {
	at, persons, named := map[string]int{}, map[string]string{}, map[int]int{}
	person := ""
	for i, e := range branch {
		stored, _ := e.Data.(session.Item)
		switch item := stored.Item.(type) {
		case protocol.Message:
			if item.Role == protocol.RoleUser {
				person = textOf(item)
			}
		case protocol.FunctionCall:
			var args struct {
				Image int `json:"image"`
			}
			if item.Name == describeImage && json.Unmarshal([]byte(item.Arguments), &args) == nil {
				named[args.Image] = i
			}
		}
		at[e.ID], persons[e.ID] = i, person
	}
	var images []unseen
	for _, m := range session.Media(branch) {
		if _, ok := m.Part.(protocol.InputImage); ok && named[m.Number] <= at[m.Entry] {
			images = append(images, unseen{m, persons[m.Entry]})
		}
	}
	return images
}

func textOf(m protocol.Message) string {
	var texts []string
	for _, part := range m.Content {
		if t, ok := part.(protocol.InputText); ok {
			texts = append(texts, t.Text)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func (u unseen) question() string {
	if u.person == "" {
		return describe
	}
	return describe + serving + shorten(u.person)
}

func shorten(text string) string {
	n := 0
	for i := range text {
		if n == mostText {
			return text[:i] + textCut
		}
		n++
	}
	return text
}

func (a *answer) handImage(img unseen) handed {
	question := img.question()
	arguments, _ := json.Marshal(imageArguments{img.Number, question}, jsontext.AllowInvalidUTF8(true))
	return handed{name: describeImage, arguments: string(arguments), ask: func(ctx context.Context) (string, error) {
		return a.askVision(ctx, img.Part, question)
	}}
}

func (a *answer) askVision(ctx context.Context, image protocol.ContentPart, question string) (string, error) {
	var resp *protocol.Response
	err := a.send(ctx, "vision", func(ctx context.Context) (err error) {
		resp, err = a.vision.Client.Generate(ctx, &protocol.Request{Model: a.vision.Name, Input: []protocol.Item{
			protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{image, protocol.InputText{Text: question}}},
		}})
		return err
	})
	if err != nil {
		return "", err
	}
	return read("vision", resp)
}

func (a *answer) describeImage() tool.Tool {
	return tool.Tool{
		Name: describeImage,
		Description: "Asks a model that sees images a question about one image of this conversation. " +
			"Each image you can't receive is described for you once, without your asking. Call this for what " +
			"its description leaves out, or to try again when it failed.",
		Parameters: jsontext.Value(fmt.Sprintf(`{"type":"object","properties":{`+
			`"image":{"type":"integer","minimum":1,"description":"The image's number, such as 2 for image 2."},`+
			`"question":{"type":"string","description":"The question, complete in itself, since the model sees only the image. At most %d characters."}},`+
			`"required":["image","question"],"additionalProperties":false}`, mostText)),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
		Normalize: func(_ context.Context, raw jsontext.Value) (jsontext.Value, error) {
			args, err := decodeImage(raw)
			if err != nil {
				return nil, err
			}
			return json.Marshal(args)
		},
		Run: func(ctx context.Context, call tool.Call) (tool.Result, error) {
			args, err := decodeImage(call.Arguments)
			if err != nil {
				return tool.Result{}, err
			}
			image, err := find(a.session.Branch(), args.Image)
			if err != nil {
				return tool.Result{}, err
			}
			text, err := a.askVision(ctx, image, args.Question)
			return tool.Text(text), err
		},
	}
}

func decodeImage(raw jsontext.Value) (imageArguments, error) {
	var args imageArguments
	if err := json.Unmarshal(raw, &args, json.RejectUnknownMembers(true)); err != nil {
		return args, fmt.Errorf("the arguments of %s are wrong: give image, a whole number, and question, a string, alone: %w", describeImage, err)
	}
	if err := args.check(); err != nil {
		return args, fmt.Errorf("the arguments of %s are wrong: %w", describeImage, err)
	}
	return args, nil
}

func find(branch []session.Entry, number int) (protocol.ContentPart, error) {
	images := 0
	for _, m := range session.Media(branch) {
		if _, ok := m.Part.(protocol.InputImage); !ok {
			continue
		}
		if m.Number == number {
			return m.Part, nil
		}
		images++
	}
	switch images {
	case 0:
		return nil, fmt.Errorf("there is no image %d: the conversation has no images", number)
	case 1:
		return nil, fmt.Errorf("there is no image %d: the conversation has one, image 1", number)
	}
	return nil, fmt.Errorf("there is no image %d: the conversation has images 1 to %d", number, images)
}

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

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	describeImage = "describe_image"

	mostText = 4000

	depict  = "Describe this image in detail for someone who can't see it, and transcribe all of its text exactly."
	serving = "\n\nGive the most detail on what this message from the person asks about:\n\n"
	textCut = "\n[the middle of the message is cut]\n"
)

type imageArguments struct {
	Image    int    `json:"image"`
	Question string `json:"question"`
}

func (imageArguments) shape() string {
	return "image, a whole number, and question, a string, alone"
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

func textOf(m protocol.Message) string {
	var texts []string
	for _, part := range m.Content {
		if t, ok := part.(protocol.InputText); ok {
			texts = append(texts, t.Text)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func (u untaken) question() string {
	if u.person == "" {
		return depict
	}
	return depict + serving + shorten(u.person)
}

func shorten(text string) string {
	if utf8.RuneCountInString(text) <= mostText {
		return text
	}
	head, tail := 0, len(text)
	for range mostText / 2 {
		_, size := utf8.DecodeRuneInString(text[head:])
		head += size
	}
	for range mostText - mostText/2 {
		_, size := utf8.DecodeLastRuneInString(text[:tail])
		tail -= size
	}
	return text[:head] + textCut + text[tail:]
}

func (a *answer) handImage(image protocol.InputImage, u untaken) handed {
	question := u.question()
	arguments, _ := json.Marshal(imageArguments{u.Number, question}, jsontext.AllowInvalidUTF8(true))
	return handed{name: describeImage, arguments: string(arguments), ask: func(ctx context.Context) (string, []hook.Usage, error) {
		return a.describe(ctx, image, question)
	}}
}

func (a *answer) describe(ctx context.Context, image protocol.InputImage, question string) (string, []hook.Usage, error) {
	r, err := a.ask(ctx, a.vision, image, protocol.InputText{Text: question})
	if err != nil {
		return "", r.used, err
	}
	text, err := r.whole(a.vision)
	return text, r.used, err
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
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true, KeepOutput: true},
		Normalize: func(_ context.Context, raw jsontext.Value) (jsontext.Value, error) {
			args, err := decode[imageArguments](describeImage, raw)
			if err != nil {
				return nil, err
			}
			return json.Marshal(args)
		},
		Run: func(ctx context.Context, call tool.Call) (tool.Result, error) {
			args, err := decode[imageArguments](describeImage, call.Arguments)
			if err != nil {
				return tool.Result{}, err
			}
			image, err := find[protocol.InputImage](ctx, a.session, "image", args.Image)
			if err != nil {
				return tool.Result{}, err
			}
			text, _, err := a.describe(ctx, image, args.Question)
			return tool.Text(text), err
		},
	}
}

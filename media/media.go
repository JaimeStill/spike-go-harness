package media

import (
	"context"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

// Model is a model that media is handed to. The zero value is none.
type Model struct {
	// Client sends the model's requests, with its own retries. It is required when Name is set.
	Client *ai.Client
	// Name is the model's name at the client's endpoint. It is required when Client is set.
	Name string
}

func (m Model) configured(field string) bool {
	switch {
	case m == Model{}:
		return false
	case m.Client == nil:
		panic("media: Models.Answer requires " + field + ".Client")
	case m.Name == "":
		panic("media: Models.Answer requires " + field + ".Name")
	}
	return true
}

// Models are the models that media is handed to. Setting one is the host's permission to send it every
// image of a session whose model takes none.
type Models struct {
	// Vision describes images and answers questions about them. The zero value hands no image over.
	Vision Model
}

// Options are Models.Answer's optional inputs. The zero value is an answer whose model takes text alone.
type Options struct {
	// Images declares that the answer's model takes images, as the answer's agent.Agent.Images does.
	Images bool
	// OnHandoff, when not nil, is told of each handoff: once as it starts, with what it asks about, and
	// once with the zero Handoff when it is over, whether it ended, was cancelled, or panicked. A model
	// call with nothing to hand over tells it nothing. The answer waits on it.
	OnHandoff func(Handoff)
}

// Handoff is what a handoff under way asks about. The zero value says that none is.
type Handoff struct {
	// Images counts the images.
	Images int
}

// Answer returns the hook and the tools of one answer on s, which the host gives to the answer's
// agent.Agent: the source among its Trusted ones, and the hook after any other that adds items, whose
// images it can then hand over ahead of the same model call. Both belong to that answer alone: together they send
// at most 4 requests at once, and each request gets 2 minutes, its client's retries included. Answer
// panics when s is nil, or when a Model has only one of its fields.
//
// With no Vision model, or with Options.Images set, the hook does nothing and the source is empty.
// Otherwise:
//
// The hook, a hook.Hooks.BeforeModel, hands over each image on the session's current branch that no
// later describe_image call there names, whether a message or a tool's output holds it. So each is handed
// over once, an answer's or a fork's later calls included. The hook returns a describe_image call for
// each, then their outputs, both in the images' order. Each call has the image's number, as
// session.Media counts it, and the question Vision is asked: to describe the image and transcribe its
// text, with the first 4,000 characters of the text of the person's message that holds the image, or of
// the last one before it. Its call id starts with "handoff_" and is used once. The agent's policy isn't
// asked, and no session.ToolStart is stored.
//
// The source's one tool, describe_image, puts the model's own question about one image to Vision. It is
// read-only and replay-safe. The policy decides its calls as any other's.
//
// Either way, the output is Vision's reply, marked when the output limit cut it short. A request that
// fails or runs out of time, a refusal, and a reply with no text each make the call's output an error,
// which says what failed and never quotes the endpoint or the client's error. The handoff's other calls
// keep their results, and the image isn't handed over again. Only the answer's cancel fails the hook,
// which then returns no item, so the next answer hands over the same images.
func (m Models) Answer(s *session.Session, opts Options) (hook.Hooks, tool.Source) {
	if s == nil {
		panic("media: Models.Answer requires a Session")
	}
	if !m.Vision.configured("Vision") || opts.Images {
		return hook.Hooks{}, tool.List(nil)
	}
	a := &answer{session: s, vision: m.Vision, onHandoff: opts.OnHandoff, slots: make(chan struct{}, atOnce)}
	return hook.Hooks{BeforeModel: a.beforeModel}, tool.List{a.describeImage()}
}

type answer struct {
	session   *session.Session
	vision    Model
	onHandoff func(Handoff)
	slots     chan struct{}
}

func (a *answer) beforeModel(ctx context.Context, _ int, _ *protocol.Request) ([]protocol.Item, error) {
	images := undescribed(a.session.Branch())
	if len(images) == 0 {
		return nil, nil
	}
	if a.onHandoff != nil {
		a.onHandoff(Handoff{Images: len(images)})
		defer a.onHandoff(Handoff{})
	}
	calls := make([]handed, 0, len(images))
	for _, img := range images {
		calls = append(calls, a.handImage(img))
	}
	return carryOut(ctx, calls)
}

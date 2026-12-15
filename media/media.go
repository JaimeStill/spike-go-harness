package media

import (
	"context"
	"errors"
	"fmt"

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
// image, or every audio clip, of a session whose model takes none.
type Models struct {
	// Vision describes images and answers questions about them. The zero value hands no image over.
	Vision Model
	// Audio transcribes audio clips. Its client's format must carry audio, as Chat Completions does,
	// and its model must take clips of 30 s. The zero value hands no clip over.
	Audio Model
}

// Options are Models.Answer's optional inputs. The zero value is an answer whose model takes text alone.
type Options struct {
	// Images declares that the answer's model takes images, as the answer's agent.Agent.Images does.
	Images bool
	// Audio declares that the answer's model takes audio clips, as the answer's agent.Agent.Audio does.
	Audio bool
	// OnHandoff, when not nil, is told of each handoff: once as it starts, with what it asks about, and
	// once with the zero Handoff when it is over, whether it ended, was cancelled, or panicked. A model
	// call with nothing to hand over, or only media whose bytes are missing, tells it nothing. The answer
	// waits on it.
	OnHandoff func(Handoff)
}

// Handoff is what a handoff under way asks about. The zero value says that none is.
type Handoff struct {
	// Images counts the images.
	Images int
	// Clips counts the audio clips, a long one once, however many requests it takes.
	Clips int
}

// Answer returns the hook and the tools of one answer on s, which the host gives to the answer's
// agent.Agent: the source among its Trusted ones, and the hook after any other that adds items, whose
// media it can then hand over ahead of the same model call. Both belong to that answer alone: together
// they send at most 4 requests at once, to both models, and each request gets 2 minutes, its client's
// retries included. Answer panics when s is nil, or when a Model has only one of its fields.
//
// Images are handed to Vision, unless it isn't set or Options.Images is. Audio clips are handed to Audio,
// unless it isn't set or Options.Audio is. With neither kind to hand over, the hook does nothing and the
// source is empty.
//
// The hook, a hook.Hooks.BeforeModel, hands over each image on the session's current branch that no later
// describe_image call there names, whether a message or a tool's output holds it, and each clip in a message
// there that no later transcribe_audio call names. So each is handed over once, an answer's or a fork's later
// calls included. The hook returns a call of that tool for each, then their outputs, both in the media's order
// on the branch. Each call has the number of its image or clip, as session.Media counts it. An image or a clip
// that the branch's last session.Checkpoint has summarized isn't handed over, unless a session.Pin in force at
// the Checkpoint keeps it, and the model can still ask about it by its number. A describe_image call also has
// the question Vision is asked: to describe the image and transcribe its text, with the text of the person's
// message that holds the image, or of the last one before it. Text of more than 4,000 characters keeps its
// first 2,000 and its last 2,000, with "[the middle of the message is cut]" on a line between them. A call id
// starts with "handoff_" and is used once. The agent's policy isn't asked, and no session.ToolStart is stored.
//
// Beside them its hook.Added has a hook.Usage for each reply it got, in the calls' order and a long clip's
// windows in theirs, which the agent stores after the outputs. Its Model is the one the endpoint reports, or
// Model.Name when it reports none. A refused, empty, or cut-short reply has one, and a request that failed has
// none. What the source's tools use isn't reported.
//
// The source has a tool for each kind handed over: describe_image puts the model's own question about one
// image to Vision, and transcribe_audio has Audio transcribe one clip again. Both are read-only and
// replay-safe, and declare that their outputs aren't cleared, as tool.Facts's KeepOutput says. The session
// keeps that with each output, so it holds after a move to a model that isn't offered the tools. The policy
// decides their calls as any other's.
//
// Either way, the output is the model's reply, marked when the output limit cut it short. A request that
// fails or runs out of time, a refusal, and a reply with no text each make the call's output an error,
// which says what failed and never quotes the endpoint or the client's error. The handoff's other calls
// keep their results, and the image or clip isn't handed over again. An image or clip whose bytes are
// missing from the session's store also makes its call's output an error, with no request, such as "the
// file of image 2 is missing". Only the answer's cancel, and an image or clip that the session can't load
// for another reason, fail the hook, which then returns no item and no usage, so the next answer hands over
// the same media.
//
// # Long clips
//
// A WAV of 16 kHz mono 16-bit PCM is sent whole up to 30 s. Its samples are those its header gives, or all
// that the file holds when the header gives none or more than that. A longer one is cut into windows of
// at most 30 s, each ending in a silence where there is one and starting 2 s before the last one's end.
// Each window is one request, a WAV of its own, and the output is their transcripts joined, the words
// that two windows share given once. A window that fails leaves the others' text, with a line in its
// place that gives the time that no window covers and the reason, such as "[0:30 to 0:56 not
// transcribed: the audio model didn't answer within 2 minutes]". A line follows the text of a window
// whose reply was cut short, "[cut: the reply for 0:28 to 0:58 reached its output limit]". A window with
// an empty reply is silence, and adds nothing. The output is an error when every window fails, or when
// every reply is empty.
//
// Any other clip, an MP3, a WAV of another shape, or a file that can't be read as a WAV, is sent whole.
// Since a model may drop what follows its first 30 s and say nothing, the transcript ends with the line
// "[only the first 30 seconds of the clip may be covered]".
func (m Models) Answer(s *session.Session, opts Options) (hook.Hooks, tool.Source) {
	if s == nil {
		panic("media: Models.Answer requires a Session")
	}
	a := &answer{
		session: s, onHandoff: opts.OnHandoff, slots: make(chan struct{}, inFlight),
		vision: capability{m.Vision, "vision"}, audio: capability{m.Audio, "audio"},
		describes:   m.Vision.configured("Vision") && !opts.Images,
		transcribes: m.Audio.configured("Audio") && !opts.Audio,
	}
	var tools tool.List
	if a.describes {
		tools = append(tools, a.describeImage())
	}
	if a.transcribes {
		tools = append(tools, a.transcribeAudio())
	}
	if len(tools) == 0 {
		return hook.Hooks{}, tools
	}
	return hook.Hooks{BeforeModel: a.beforeModel}, tools
}

type answer struct {
	session     *session.Session
	vision      capability
	audio       capability
	describes   bool
	transcribes bool
	onHandoff   func(Handoff)
	slots       chan struct{}
}

func (a *answer) beforeModel(ctx context.Context, _ int, _ *protocol.Request) (hook.Added, error) {
	var calls []handed
	var now Handoff
	for _, u := range a.untaken(a.session.Branch()) {
		whole, err := a.session.Part(ctx, u.Entry, u.Index)
		if errors.Is(err, session.ErrMissingBytes) {
			calls = append(calls, a.handMissing(u))
			continue
		}
		if err != nil {
			return hook.Added{}, fmt.Errorf("media: loading what is handed over: %w", err)
		}
		switch part := whole.(type) {
		case protocol.InputImage:
			now.Images++
			calls = append(calls, a.handImage(part, u))
		case protocol.InputAudio:
			now.Clips++
			calls = append(calls, a.handClip(part, u))
		}
	}
	if len(calls) == 0 {
		return hook.Added{}, nil
	}
	if a.onHandoff != nil && now != (Handoff{}) {
		a.onHandoff(now)
		defer a.onHandoff(Handoff{})
	}
	return carryOut(ctx, calls)
}

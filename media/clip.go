package media

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/standards-lab/docinfer/join"
	"github.com/standards-lab/docproc/audio"
	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	transcribeAudio = "transcribe_audio"

	longest        = 30 * time.Second
	overlap        = 2 * time.Second
	wordsPerSecond = 8

	coverage  = "\n[only the first 30 seconds of the clip may be covered]"
	windowGap = "[%s not transcribed: %v]"
	windowCut = "[cut: the reply for %s reached its output limit]"
)

type clipArguments struct {
	Clip int `json:"clip"`
}

func (clipArguments) shape() string { return "clip, a whole number, alone" }

func (a clipArguments) check() error {
	if a.Clip < 1 {
		return errors.New("clip must be a clip's number, from 1")
	}
	return nil
}

func (a *answer) handClip(clip protocol.InputAudio, u untaken) handed {
	arguments, _ := json.Marshal(clipArguments{u.Number})
	return handed{name: transcribeAudio, arguments: string(arguments), ask: func(ctx context.Context) (string, []hook.Usage, error) {
		return a.transcribe(ctx, clip)
	}}
}

func (a *answer) transcribeAudio() tool.Tool {
	return tool.Tool{
		Name: transcribeAudio,
		Description: "Has a model that hears audio transcribe one audio clip of this conversation. " +
			"Each clip you can't receive is transcribed for you once, without your asking. Call this to " +
			"try again when that failed or left a part out.",
		Parameters: jsontext.Value(`{"type":"object","properties":{` +
			`"clip":{"type":"integer","minimum":1,"description":"The clip's number, such as 2 for clip 2."}},` +
			`"required":["clip"],"additionalProperties":false}`),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true, KeepOutput: true},
		Normalize: func(_ context.Context, raw jsontext.Value) (jsontext.Value, error) {
			args, err := decode[clipArguments](transcribeAudio, raw)
			if err != nil {
				return nil, err
			}
			return json.Marshal(args)
		},
		Run: func(ctx context.Context, call tool.Call) (tool.Result, error) {
			args, err := decode[clipArguments](transcribeAudio, call.Arguments)
			if err != nil {
				return tool.Result{}, err
			}
			clip, err := find[protocol.InputAudio](ctx, a.session, "clip", args.Clip)
			if err != nil {
				return tool.Result{}, err
			}
			text, _, err := a.transcribe(ctx, clip)
			return tool.Text(text), err
		},
	}
}

func (a *answer) transcribe(ctx context.Context, clip protocol.InputAudio) (string, []hook.Usage, error) {
	pcm, speech := speechOf(clip)
	if speech && int64(len(pcm)) > sampleBytes*audio.Sample(longest) {
		return a.transcribeWindows(ctx, pcm)
	}
	r, err := a.hear(ctx, clip)
	if err != nil {
		return "", r.used, err
	}
	text, err := r.whole(a.audio)
	if err != nil || speech {
		return text, r.used, err
	}
	return text + coverage, r.used, nil
}

func (a *answer) hear(ctx context.Context, clip protocol.InputAudio) (reply, error) {
	return a.ask(ctx, a.audio, protocol.InputText{Text: ai.TranscriptionInstruction("")}, clip)
}

type window struct {
	audio.Span
	reply
	err error
}

func (a *answer) transcribeWindows(ctx context.Context, pcm []byte) (string, []hook.Usage, error) {
	plan, err := planOf(pcm)
	if err != nil {
		return "", nil, err
	}
	windows := make([]window, len(plan.Windows))
	concurrently(len(windows), func(i int) {
		span := plan.Windows[i].Span
		wav := audio.WAV(pcm[sampleBytes*audio.Sample(span.Start) : sampleBytes*audio.Sample(span.End)])
		r, err := a.hear(ctx, protocol.InputAudio{Data: wav, Format: protocol.AudioFormatWAV})
		windows[i] = window{span, r, err}
	})
	var used []hook.Usage
	for _, w := range windows {
		used = append(used, w.used...)
	}
	if err := ctx.Err(); err != nil {
		return "", used, err
	}
	text, err := a.joined(windows, plan.Seams)
	return text, used, err
}

func planOf(pcm []byte) (audio.Plan, error) {
	cutter, err := audio.NewCutter(audio.Request{Limit: longest, Overlap: overlap})
	if err != nil {
		return audio.Plan{}, err
	}
	if _, err := cutter.Feed(pcm); err != nil {
		return audio.Plan{}, err
	}
	if _, err := cutter.End(); err != nil {
		return audio.Plan{}, err
	}
	return cutter.Plan(), nil
}

func (a *answer) joined(windows []window, seams []audio.Span) (string, error) {
	var reasons []string
	failed, silent := 0, 0
	texts := make([]string, len(windows))
	for i, w := range windows {
		texts[i] = w.text
		switch {
		case w.err != nil:
			failed++
			if reason := w.err.Error(); !slices.Contains(reasons, reason) {
				reasons = append(reasons, reason)
			}
		case w.text == "":
			silent++
		}
	}
	switch len(windows) {
	case failed:
		return "", fmt.Errorf("no part of the clip was transcribed: %s", strings.Join(reasons, "; "))
	case silent:
		return reply{}.whole(a.audio)
	}
	seconds := make([]float64, len(seams))
	for i, s := range seams {
		seconds[i] = s.Duration().Seconds()
	}
	t, err := join.Join(texts, seconds, join.Request{WordsPerSecond: wordsPerSecond})
	if err != nil {
		return "", err
	}
	return marked(windows, t), nil
}

func marked(windows []window, t join.Transcript) string {
	var lines []string
	from := 0
	for i, w := range windows {
		to := len(t.Words)
		if i < len(t.Seams) {
			to = t.Seams[i].Position
		}
		var mark string
		switch {
		case w.err != nil:
			mark = fmt.Sprintf(windowGap, clock(gap(windows, i)), w.err)
		case w.cut:
			mark = fmt.Sprintf(windowCut, clock(w.Span))
		case i < len(windows)-1:
			continue
		}
		if from < to {
			lines = append(lines, strings.Join(t.Words[from:to], " "))
			from = to
		}
		if mark != "" {
			lines = append(lines, mark)
		}
	}
	return strings.Join(lines, "\n")
}

func gap(windows []window, i int) audio.Span {
	span := windows[i].Span
	if i > 0 && windows[i-1].err == nil {
		span.Start = windows[i-1].End
	}
	if i < len(windows)-1 && windows[i+1].err == nil {
		span.End = windows[i+1].Start
	}
	return span
}

func clock(s audio.Span) string {
	from, to := s.Start/time.Second, (s.End+time.Second-1)/time.Second
	return fmt.Sprintf("%d:%02d to %d:%02d", from/60, from%60, to/60, to%60)
}

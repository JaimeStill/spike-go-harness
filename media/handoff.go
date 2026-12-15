package media

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"sync"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
)

type handed struct {
	name      string
	arguments string
	ask       func(context.Context) (string, []hook.Usage, error)
}

type untaken struct {
	session.Medium
	person string
}

type naming struct {
	tool   string
	number int
}

type holder struct {
	index   int
	message bool
	person  string
}

func (a *answer) untaken(branch []session.Entry) []untaken {
	holders, named := map[string]holder{}, map[naming]int{}
	person := ""
	for i, e := range branch {
		stored, _ := e.Data.(session.Item)
		message, isMessage := stored.Item.(protocol.Message)
		if isMessage && message.Role == protocol.RoleUser {
			person = textOf(message)
		}
		if call, ok := stored.Item.(protocol.FunctionCall); ok {
			named[names(call)] = i
		}
		holders[e.ID] = holder{i, isMessage, person}
	}
	sent := map[string]bool{}
	for _, e := range session.Compacted(branch) {
		sent[e.ID] = true
	}
	var media []untaken
	for _, m := range session.Media(branch) {
		if !sent[m.Entry] {
			continue
		}
		h := holders[m.Entry]
		var by string
		switch m.Part.(type) {
		case protocol.InputImage:
			if a.describes {
				by = describeImage
			}
		case protocol.InputAudio:
			if a.transcribes && h.message {
				by = transcribeAudio
			}
		}
		if by != "" && named[naming{by, m.Number}] <= h.index {
			media = append(media, untaken{m, h.person})
		}
	}
	return media
}

func names(call protocol.FunctionCall) naming {
	switch call.Name {
	case describeImage:
		var args struct {
			Image int `json:"image"`
		}
		if json.Unmarshal([]byte(call.Arguments), &args) == nil {
			return naming{describeImage, args.Image}
		}
	case transcribeAudio:
		var args struct {
			Clip int `json:"clip"`
		}
		if json.Unmarshal([]byte(call.Arguments), &args) == nil {
			return naming{transcribeAudio, args.Clip}
		}
	}
	return naming{}
}

func (a *answer) handMissing(u untaken) handed {
	var h handed
	switch part := u.Part.(type) {
	case protocol.InputImage:
		h = a.handImage(part, u)
	case protocol.InputAudio:
		h = a.handClip(part, u)
	}
	h.ask = func(context.Context) (string, []hook.Usage, error) { return "", nil, missing(u.Medium) }
	return h
}

func carryOut(ctx context.Context, calls []handed) (hook.Added, error) {
	items := make([]protocol.Item, 2*len(calls))
	ids := make([]string, len(calls))
	used := make([][]hook.Usage, len(calls))
	for i, c := range calls {
		ids[i] = "handoff_" + rand.Text()
		items[i] = protocol.FunctionCall{CallID: ids[i], Name: c.name, Arguments: c.arguments}
	}
	concurrently(len(calls), func(i int) {
		text, spent, err := calls[i].ask(ctx)
		used[i] = spent
		items[len(calls)+i] = output(ids[i], text, err)
	})
	if err := ctx.Err(); err != nil {
		return hook.Added{}, fmt.Errorf("media: the handoff was cut off: %w", err)
	}
	return hook.Added{Items: items, Usage: slices.Concat(used...)}, nil
}

func concurrently(n int, do func(int)) {
	var wg sync.WaitGroup
	var first sync.Once
	var raised any
	for i := range n {
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					first.Do(func() { raised = r })
				}
			}()
			do(i)
		})
	}
	wg.Wait()
	if raised != nil {
		panic(raised)
	}
}

func output(callID, text string, err error) protocol.FunctionCallOutput {
	if err == nil {
		return protocol.FunctionCallOutput{CallID: callID, OutputParts: []protocol.ContentPart{protocol.InputText{Text: text}}}
	}
	b, _ := json.Marshal(struct {
		Error string `json:"error"`
	}{err.Error()}, jsontext.AllowInvalidUTF8(true))
	return protocol.FunctionCallOutput{CallID: callID, Output: string(b)}
}

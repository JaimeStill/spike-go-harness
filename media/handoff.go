package media

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"sync"

	"github.com/standards-lab/go-ai/protocol"
)

type handed struct {
	name      string
	arguments string
	ask       func(context.Context) (string, error)
}

func carryOut(ctx context.Context, calls []handed) ([]protocol.Item, error) {
	items := make([]protocol.Item, 2*len(calls))
	var wg sync.WaitGroup
	var first sync.Once
	var raised any
	for i, c := range calls {
		id := "handoff_" + rand.Text()
		items[i] = protocol.FunctionCall{CallID: id, Name: c.name, Arguments: c.arguments}
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					first.Do(func() { raised = r })
				}
			}()
			text, err := c.ask(ctx)
			items[len(calls)+i] = output(id, text, err)
		})
	}
	wg.Wait()
	if raised != nil {
		panic(raised)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("media: the handoff was cut off: %w", err)
	}
	return items, nil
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

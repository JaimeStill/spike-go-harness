package media

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
)

const (
	inFlight = 4
	patience = 2 * time.Minute

	reasonMaxTokens = protocol.IncompleteReason("max_tokens")

	replyCut = "\n[cut: the reply reached its output limit]"
)

type capability struct {
	Model
	kind string
}

func (a *answer) ask(ctx context.Context, c capability, parts ...protocol.ContentPart) (reply, error) {
	var resp *protocol.Response
	err := a.send(ctx, c.kind, func(ctx context.Context) (err error) {
		resp, err = c.Client.Generate(ctx, &protocol.Request{Model: c.Name, Input: []protocol.Item{
			protocol.Message{Role: protocol.RoleUser, Content: parts},
		}})
		return err
	})
	if err != nil {
		return reply{}, err
	}
	r, err := read(c.kind, resp)
	r.used = []hook.Usage{{Model: cmp.Or(resp.Model, c.Name), Tokens: resp.Usage}}
	return r, err
}

func (a *answer) send(ctx context.Context, model string, request func(context.Context) error) error {
	select {
	case a.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-a.slots }()
	bounded, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	err := request(bounded)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return explain(model, err, bounded.Err() != nil)
}

func explain(model string, err error, late bool) error {
	if refused, ok := errors.AsType[*ai.APIError](err); ok {
		return fmt.Errorf("the %s model's endpoint answered with status %d %s", model, refused.Status, http.StatusText(refused.Status))
	}
	if late {
		return fmt.Errorf("the %s model didn't answer within %.0f minutes", model, patience.Minutes())
	}
	if _, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("the connection to the %s model failed", model)
	}
	return fmt.Errorf("the request to the %s model failed", model)
}

type reply struct {
	text string
	cut  bool
	used []hook.Usage
}

func (r reply) whole(c capability) (string, error) {
	switch {
	case r.text == "":
		return "", fmt.Errorf("the %s model's reply was empty", c.kind)
	case r.cut:
		return r.text + replyCut, nil
	}
	return r.text, nil
}

func read(model string, resp *protocol.Response) (reply, error) {
	if refusal, ok := refused(resp); ok {
		return reply{}, fmt.Errorf("the %s model refused: %s", model, refusal)
	}
	cut := false
	if resp.Status != protocol.StatusCompleted {
		var reason protocol.IncompleteReason
		if resp.IncompleteDetails != nil {
			reason = resp.IncompleteDetails.Reason
		}
		switch reason {
		case protocol.ReasonMaxOutputTokens, reasonMaxTokens:
			cut = true
		case protocol.ReasonContentFilter:
			return reply{}, fmt.Errorf("the %s model's content filter stopped its reply", model)
		default:
			return reply{}, fmt.Errorf("the %s model's reply broke off", model)
		}
	}
	text := strings.TrimSpace(resp.OutputText())
	if text == "" && cut {
		return reply{}, fmt.Errorf("the %s model reached its output limit before it wrote any text", model)
	}
	return reply{text: text, cut: cut}, nil
}

func refused(resp *protocol.Response) (string, bool) {
	for _, item := range resp.Output {
		m, _ := item.(protocol.Message)
		for _, part := range m.Content {
			if r, ok := part.(protocol.Refusal); ok {
				return r.Refusal, true
			}
		}
	}
	return "", false
}

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"
)

const (
	tokenFailure = "ai: generate stream: token: "

	clientTimeout = "(Client.Timeout "

	parseFailure = "The model produced output that does not match the expected"

	unparsedReply       = "Your last reply couldn't be parsed and was discarded. Answer again, either in plain text or with well-formed tool calls."
	unparsedForcedReply = "Your last reply couldn't be parsed and was discarded. Answer again with well-formed tool calls."
)

type failedResponse struct {
	code, message string
}

func (e *failedResponse) Error() string {
	return fmt.Sprintf("response failed: %s: %s", e.code, e.message)
}

func parseError(err error) bool {
	if e, ok := errors.AsType[*ai.APIError](err); ok {
		return e.Status == http.StatusInternalServerError && strings.Contains(e.Message, parseFailure)
	}
	e, ok := errors.AsType[*failedResponse](err)
	return ok && strings.Contains(e.message, parseFailure)
}

func askAgain(forced bool) protocol.Message {
	text := unparsedReply
	if forced {
		text = unparsedForcedReply
	}
	return protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text}}}
}

func brokenStream(err error) bool {
	if !errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	_, unanswered := errors.AsType[*url.Error](err)
	return !unanswered && !strings.HasPrefix(err.Error(), tokenFailure)
}

func nameClientTimeout(ctx context.Context, err error) error {
	if ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if text := err.Error(); strings.HasPrefix(text, tokenFailure) || !strings.Contains(text, clientTimeout) {
		return err
	}
	return fmt.Errorf("the HTTP client's total timeout, http.Client.Timeout, ended the request; "+
		"leave it unset and bound a stream's silence with go-ai's Options.StreamIdleTimeout: %w", err)
}

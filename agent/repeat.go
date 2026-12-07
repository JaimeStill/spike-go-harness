package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

const (
	tokenFailure = "ai: generate stream: token: "

	clientTimeout = "(Client.Timeout "
)

func brokenStream(ctx context.Context, err error) bool {
	if ctx.Err() != nil || !errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) {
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

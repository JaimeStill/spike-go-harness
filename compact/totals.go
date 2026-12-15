package compact

import (
	"context"
	"fmt"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

// Totals are the tokens requests used, by the name of the model that replied, as a session.Response's or a
// session.Usage's Model has it: the one the endpoint reported, or the request's own when it reported none.
type Totals map[string]protocol.Usage

// Add adds to t what each of entries used: the Usage of a session.Response and the Tokens of a session.Usage.
// It skips an entry that a fork copied, whose tokens the session it came from spent. t must not be nil.
func (t Totals) Add(entries ...session.Entry) {
	for _, e := range entries {
		if e.Copied {
			continue
		}
		switch data := e.Data.(type) {
		case session.Response:
			t[data.Model] = sum(t[data.Model], data.Usage)
		case session.Usage:
			t[data.Model] = sum(t[data.Model], data.Tokens)
		}
	}
}

func sum(a, b protocol.Usage) protocol.Usage {
	a.InputTokens += b.InputTokens
	a.OutputTokens += b.OutputTokens
	a.TotalTokens += b.TotalTokens
	a.InputTokensDetails.CachedTokens += b.InputTokensDetails.CachedTokens
	a.OutputTokensDetails.ReasoningTokens += b.OutputTokensDetails.ReasoningTokens
	return a
}

// Total returns what entries used, as Totals.Add counts it. With the entries of session.Session.LastAnswer,
// it is what that answer used, across its stops, its resumes, and its restarts. It is never nil.
func Total(entries ...session.Entry) Totals {
	t := Totals{}
	t.Add(entries...)
	return t
}

// SessionTotal returns what the session with id used, on every branch of it, as Totals.Add counts it. It
// reads the session from sessions, and leaves out what its children used, which are sessions of their own.
func SessionTotal(ctx context.Context, sessions session.Sessions, id string) (Totals, error) {
	t := Totals{}
	for e, err := range sessions.Read(ctx, id, 0) {
		if err != nil {
			return nil, fmt.Errorf("compact: totalling what session %q used: %w", id, err)
		}
		t.Add(e)
	}
	return t, nil
}

package live

import (
	"fmt"
	"time"
)

// Summary is what an alias's records show.
type Summary struct {
	// Alias is the alias.
	Alias Alias
	// Requests counts its records, and Overflows those whose reply came from Azure.
	Requests, Overflows int
	// Headers is the longest wait for a reply's headers, which no idle timeout bounds.
	Headers time.Duration
	// Silence is the longest silence of a reply's body.
	Silence time.Duration
	// Tokens sums the token counts of the replies that reported them.
	Tokens Tokens
	// Timeout is the alias's idle timeout as it stands, and Confirmed what ConfirmTimeout makes of it.
	// Both are zero for an alias with no idle timeout.
	Timeout, Confirmed time.Duration
}

// Summarize returns the Summary of each alias that has a record, in the order Agent, Vision, Audio, and
// Frontier.
func Summarize(records []Record) []Summary {
	var out []Summary
	for _, alias := range aliases {
		s := Summary{Alias: alias, Timeout: alias.IdleTimeout()}
		for _, r := range records {
			if r.Alias != alias {
				continue
			}
			s.Requests++
			if r.Overflow != "" {
				s.Overflows++
			}
			s.Headers = max(s.Headers, time.Duration(r.HeadersMS)*time.Millisecond)
			s.Silence = max(s.Silence, time.Duration(r.SilenceMS)*time.Millisecond)
			if r.Tokens != nil {
				s.Tokens.Input += r.Tokens.Input
				s.Tokens.Cached += r.Tokens.Cached
				s.Tokens.Output += r.Tokens.Output
				s.Tokens.Reasoning += r.Tokens.Reasoning
			}
		}
		if s.Requests == 0 {
			continue
		}
		if s.Timeout > 0 {
			s.Confirmed = ConfirmTimeout(s.Timeout, s.Silence)
		}
		out = append(out, s)
	}
	return out
}

// ConfirmTimeout returns the idle timeout to use after a run whose longest silence was silence:
// current when it is at least twice that, and otherwise twice that, rounded up to a minute. It never
// returns less than current.
func ConfirmTimeout(current, silence time.Duration) time.Duration {
	needed := 2 * silence
	if current >= needed {
		return current
	}
	return (needed + time.Minute - 1) / time.Minute * time.Minute
}

// String prints the summary on one line, ending in the idle timeout to keep or raise to, if
// the alias has one.
func (s Summary) String() string {
	verdict := fmt.Sprintf("keep the idle timeout at %s", s.Timeout)
	switch {
	case s.Timeout == 0:
		verdict = "no idle timeout, since its replies aren't streamed"
	case s.Confirmed != s.Timeout:
		verdict = fmt.Sprintf("raise the idle timeout from %s to %s", s.Timeout, s.Confirmed)
	}
	return fmt.Sprintf("%s: %d requests, %d overflowed; longest wait for headers %s; longest silence %s; tokens: %d input (%d cached), %d output (%d reasoning); %s",
		s.Alias, s.Requests, s.Overflows, s.Headers, s.Silence, s.Tokens.Input, s.Tokens.Cached, s.Tokens.Output, s.Tokens.Reasoning, verdict)
}

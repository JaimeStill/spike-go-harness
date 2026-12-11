package live_test

import (
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

func TestConfirmTimeout(t *testing.T) {
	const current = 5 * time.Minute
	for name, tc := range map[string]struct{ current, silence, want time.Duration }{
		"no silence":                 {current, 0, current},
		"far under half":             {current, time.Second, current},
		"exactly half":               {current, 150 * time.Second, current},
		"just over half":             {current, 150*time.Second + time.Millisecond, 6 * time.Minute},
		"rounded up":                 {current, 200 * time.Second, 7 * time.Minute},
		"twice it a whole minute":    {current, 4 * time.Minute, 8 * time.Minute},
		"cut short by the limit":     {current, current + time.Millisecond, 11 * time.Minute},
		"exactly half a part minute": {90 * time.Second, 45 * time.Second, 90 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			if got := live.ConfirmTimeout(tc.current, tc.silence); got != tc.want {
				t.Errorf("ConfirmTimeout(%s, %s) = %s, want %s", tc.current, tc.silence, got, tc.want)
			}
		})
	}
}

func TestSummarize(t *testing.T) {
	long := live.FrontierIdleTimeout
	got := live.Summarize([]live.Record{
		{Alias: live.Frontier, HeadersMS: 10, SilenceMS: long.Milliseconds()},
		{Alias: live.Agent, HeadersMS: 900, SilenceMS: 100, Tokens: &live.Tokens{Input: 5, Cached: 2, Output: 3, Reasoning: 1}},
		{Alias: live.Agent, HeadersMS: 20, SilenceMS: 2500, Overflow: "azure", Tokens: &live.Tokens{Input: 10, Cached: 4, Output: 6, Reasoning: 2}},
		{Alias: live.Frontier, HeadersMS: 5, SilenceMS: 7},
		{Alias: live.Audio, HeadersMS: 4000, SilenceMS: 3},
	})
	want := []live.Summary{
		{
			Alias: live.Agent, Requests: 2, Overflows: 1, Headers: 900 * time.Millisecond, Silence: 2500 * time.Millisecond,
			Tokens:  live.Tokens{Input: 15, Cached: 6, Output: 9, Reasoning: 3},
			Timeout: live.AgentIdleTimeout, Confirmed: live.AgentIdleTimeout,
		},
		{Alias: live.Audio, Requests: 1, Headers: 4 * time.Second, Silence: 3 * time.Millisecond},
		{
			Alias: live.Frontier, Requests: 2, Headers: 10 * time.Millisecond, Silence: long,
			Timeout: long, Confirmed: 2 * long,
		},
	}
	if len(got) != len(want) {
		t.Fatalf("Summarize = %+v, want the three aliases", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("summary %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	for i, verdict := range []string{"keep the idle timeout at " + live.AgentIdleTimeout.String(), "no idle timeout, since its replies aren't streamed", "raise the idle timeout from " + long.String() + " to " + (2 * long).String()} {
		if s := got[i].String(); !strings.HasSuffix(s, verdict) {
			t.Errorf("String = %q, want it to end %q", s, verdict)
		}
	}
	if got := live.Summarize(nil); len(got) != 0 {
		t.Errorf("Summarize(nil) = %+v, want none", got)
	}
}

package live

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// Record is one request a Session sent, as its line in the results file. Its times are whole
// milliseconds, rounded up. It holds nothing of the request's headers or of either body's text.
type Record struct {
	// Time is when the request was sent.
	Time time.Time `json:"time"`
	// Alias is the alias it was sent to.
	Alias Alias `json:"alias"`
	// Format is its wire format's route, such as "chat/completions".
	Format string `json:"format"`
	// Scenario names the scenario that sent it.
	Scenario string `json:"scenario"`
	// Run is the scenario's run, from 1.
	Run int `json:"run"`
	// Status is the reply's HTTP status; 0 when no reply came.
	Status int `json:"status"`
	// Overflow is the reply's x-gateway-overflow header, such as "azure"; empty when it has none.
	Overflow string `json:"overflow"`
	// HeadersMS is the wait for the reply's headers, or for the failure when no reply came.
	HeadersMS int64 `json:"headers_ms"`
	// SilenceMS is the longest wait for the body's next bytes, the first bytes and the wait that the
	// body's end or failure cut short included. The reader's own time between reads isn't counted.
	SilenceMS int64 `json:"silence_ms"`
	// TotalMS is the time from sending the request to the end of the last read.
	TotalMS int64 `json:"total_ms"`
	// Tokens are the reply's token counts; nil when the reply reported none.
	Tokens *Tokens `json:"tokens"`
}

// Tokens are the token counts a reply's usage reports.
type Tokens struct {
	// Input counts the input's tokens, Cached included.
	Input int `json:"input"`
	// Cached counts the input tokens served from the endpoint's cache.
	Cached int `json:"cached"`
	// Output counts the generated tokens, Reasoning included.
	Output int `json:"output"`
	// Reasoning counts the generated tokens spent on reasoning.
	Reasoning int `json:"reasoning"`
}

// Records returns every Record in the results file, oldest first; none when the file is missing.
func (s *Session) Records() ([]Record, error) {
	var records []Record
	err := lock(s.results, os.O_RDONLY, syscall.LOCK_SH, func(f *os.File) (err error) {
		records, err = readLines[Record](f)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("live: read the results: %w", err)
	}
	return records, nil
}

func (s *Session) record(r Record) {
	err := lockAppend(s.results, func(f *os.File) error { return writeLine(f, r) })
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.errs = append(s.errs, fmt.Errorf("live: record a request to %s: %w", r.Alias, err))
	}
}

func milliseconds(d time.Duration) int64 {
	return int64((d + time.Millisecond - 1) / time.Millisecond)
}

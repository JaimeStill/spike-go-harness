package live

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// ErrCap is the error of a request to Frontier once MaxFrontierRequests were sent. The request isn't
// sent.
var ErrCap = errors.New("live: the frontier alias has had its most requests")

// ErrLedger is the error of a request to Frontier that can't be counted: the ledger can't be read or
// written, or it holds fewer requests than the results file. The request isn't sent.
var ErrLedger = errors.New("live: the frontier ledger can't count the request")

type entry struct {
	Time     time.Time `json:"time"`
	Format   string    `json:"format"`
	Scenario string    `json:"scenario"`
	Run      int       `json:"run"`
}

func (s *Session) count(e entry) error {
	err := lockAppend(s.ledger, func(f *os.File) error {
		n, err := s.counted(f)
		if err != nil {
			return err
		}
		if n >= MaxFrontierRequests {
			return fmt.Errorf("%w, %d, as %s records; raising the cap is the architect's decision", ErrCap, MaxFrontierRequests, s.ledger)
		}
		return writeLine(f, e)
	})
	if err != nil && !errors.Is(err, ErrCap) {
		return fmt.Errorf("%w: %v; restore that file from what was sent, never by emptying it", ErrLedger, err)
	}
	return err
}

func (s *Session) counted(f *os.File) (int, error) {
	entries, err := readLines[entry](f)
	if err != nil {
		return 0, err
	}
	for i, e := range entries {
		if e.Time.IsZero() {
			return 0, fmt.Errorf("%s line %d has no time", f.Name(), i+1)
		}
	}
	records, err := s.Records()
	if err != nil {
		return 0, err
	}
	recorded := 0
	for _, r := range records {
		if r.Alias == Frontier {
			recorded++
		}
	}
	if recorded > len(entries) {
		return 0, fmt.Errorf("%s holds %d requests, and %s holds %d", f.Name(), len(entries), s.results, recorded)
	}
	return len(entries), nil
}

// FrontierRequests returns how many requests the ledger counts; a missing ledger counts none.
func (s *Session) FrontierRequests() (int, error) {
	var n int
	err := lock(s.ledger, os.O_RDONLY, syscall.LOCK_SH, func(f *os.File) (err error) {
		n, err = s.counted(f)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("live: read the ledger: %w", err)
	}
	return n, nil
}

package live

import (
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Session is one run of the live tests. Its transports share its two files, the ledger and the
// results, with every other run whose session names the same directory. It is safe for concurrent
// use.
type Session struct {
	ledger, results string
	overflowed      atomic.Bool
	mu              sync.Mutex
	errs            []error
}

// NewSession returns a Session that keeps its files in dir: live-frontier-ledger.jsonl, a line for
// each request counted against MaxFrontierRequests, and live-results.jsonl, a Record for each request
// to either alias. It creates nothing until a request is sent.
func NewSession(dir string) *Session {
	return &Session{
		ledger:  filepath.Join(dir, "live-frontier-ledger.jsonl"),
		results: filepath.Join(dir, "live-results.jsonl"),
	}
}

// Err returns the failures to write a finished reply's Record, joined; nil when each was written.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Join(s.errs...)
}

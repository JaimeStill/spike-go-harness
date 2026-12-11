package live

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/standards-lab/go-ai/format"
)

const (
	overflowHeader = "X-Gateway-Overflow"

	overflowFix = "this run sends nothing more to any alias; bring the overflowing alias's row back up, then run again"
)

var limitMembers = map[string]string{
	"chat/completions": "max_completion_tokens",
	"messages":         "max_tokens",
	"responses":        "max_output_tokens",
}

// ErrOutputLimit is the error of a request whose body doesn't set its format's output limit to a
// number from 1 to MaxOutputTokens, unless it is a Vision or Audio request that sets none. The request
// isn't sent.
var ErrOutputLimit = errors.New("live: the request's output limit is missing or too high")

// ErrAddress is the error of a request to any alias but Frontier whose URL names another alias, such as
// Frontier, which it would reach uncounted. The request isn't sent.
var ErrAddress = errors.New("live: the alias's address is another alias's")

// ErrOverflow is the error of a request to any alias but Frontier whose reply came from Azure, the
// gateway's overflow, and of every later request to any alias in the same Session, Frontier included,
// which isn't sent or counted.
var ErrOverflow = errors.New("live: an alias overflowed to Azure, which spends credit")

// Call says what a transport's requests belong to.
type Call struct {
	// Alias is the alias the requests go to. It is required.
	Alias Alias
	// Format is the wire format they are sent in, which reads each reply's token counts. It is
	// required.
	Format format.Format
	// Scenario names the scenario that sends them.
	Scenario string
	// Run is the scenario's run, from 1.
	Run int
}

type transport struct {
	session *Session
	base    http.RoundTripper
	call    Call
}

// Transport returns a transport that sends call's requests through base, each limited and recorded.
// It refuses a request with ErrOutputLimit, ErrAddress, or ErrOverflow, or when the results file can't
// be written. One to Frontier is then counted in the ledger, or refused with ErrCap or ErrLedger. A
// counted request stays counted whether or not a reply comes. The Record is written once the reply's
// body is closed, or once the request fails.
//
// It panics when base or call.Format is nil, or call.Alias is unknown.
func (s *Session) Transport(base http.RoundTripper, call Call) http.RoundTripper {
	switch {
	case base == nil:
		panic("live: Session.Transport requires a base transport")
	case call.Format == nil:
		panic("live: Session.Transport requires a Call.Format")
	case !slices.Contains(aliases, call.Alias):
		panic(fmt.Sprintf("live: Session.Transport requires a Call.Alias of %q, not %q", aliases, call.Alias))
	}
	return &transport{session: s, base: base, call: call}
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		if err := errors.Join(err, req.Body.Close()); err != nil {
			return nil, fmt.Errorf("live: read the request's body: %w", err)
		}
	}
	if err := t.admit(req, body); err != nil {
		return nil, err
	}
	out := req.Clone(req.Context())
	out.Body = io.NopCloser(bytes.NewReader(body))
	r := Record{Time: time.Now(), Alias: t.call.Alias, Format: t.call.Format.Route(), Scenario: t.call.Scenario, Run: t.call.Run}
	if t.call.Alias == Frontier {
		if err := t.session.count(entry{Time: r.Time, Format: r.Format, Scenario: r.Scenario, Run: r.Run}); err != nil {
			return nil, err
		}
	}
	start := time.Now()
	resp, err := t.base.RoundTrip(out)
	r.HeadersMS = milliseconds(time.Since(start))
	r.TotalMS = r.HeadersMS
	if err != nil {
		t.session.record(r)
		return nil, err
	}
	r.Status, r.Overflow = resp.StatusCode, resp.Header.Get(overflowHeader)
	if t.call.Alias != Frontier && r.Overflow != "" {
		t.session.overflowed.Store(true)
		_ = resp.Body.Close()
		t.session.record(r)
		return nil, fmt.Errorf("%w: %s (%s: %s); %s", ErrOverflow, t.call.Alias, overflowHeader, r.Overflow, overflowFix)
	}
	resp.Body = &measuredBody{ReadCloser: resp.Body, start: start, format: t.call.Format, contentType: resp.Header.Get("Content-Type"), record: r, save: t.session.record}
	return resp, nil
}

func (t *transport) admit(req *http.Request, body []byte) error {
	if t.call.Alias != Frontier {
		names := strings.Split(req.URL.Path, "/")
		for _, other := range aliases {
			if other != t.call.Alias && slices.Contains(names, string(other)) {
				return fmt.Errorf("%w, %s; set %s to the %s alias's base URL", ErrAddress, other, t.call.Alias.Variable(), t.call.Alias)
			}
		}
	}
	if t.session.overflowed.Load() {
		return fmt.Errorf("%w, earlier in this run; %s", ErrOverflow, overflowFix)
	}
	if err := checkLimit(t.call.Alias, t.call.Format.Route(), body); err != nil {
		return err
	}
	if err := lockAppend(t.session.results, func(*os.File) error { return nil }); err != nil {
		return fmt.Errorf("live: the results file can't be written, so the request isn't sent: %v", err)
	}
	return nil
}

func checkLimit(alias Alias, route string, body []byte) error {
	member, ok := limitMembers[route]
	if !ok {
		return fmt.Errorf("%w: the limit of a request to %s isn't known; add it to limitMembers", ErrOutputLimit, route)
	}
	var members map[string]jsontext.Value
	if err := json.Unmarshal(body, &members); err != nil {
		return fmt.Errorf("%w: the body isn't a JSON object", ErrOutputLimit)
	}
	value, set := members[member]
	if !set && (alias == Vision || alias == Audio) {
		return nil
	}
	var limit int
	if err := json.Unmarshal(value, &limit); err != nil || limit < 1 || limit > MaxOutputTokens {
		return fmt.Errorf("%w: %s is %q; set Agent.MaxOutputTokens from 1 to %d", ErrOutputLimit, member, value, MaxOutputTokens)
	}
	return nil
}

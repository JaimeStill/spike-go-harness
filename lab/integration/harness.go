package integration

import (
	"net"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/standards-lab/go-core/process/processtest"
	"github.com/standards-lab/go-web-sdk/webtest"
)

// Main is the suite's TestMain: it builds cmd/harness-lab once, with the race
// detector so the service runs under it too, runs the tests, and removes
// the build.
func Main(m *testing.M) {
	processtest.Main(m, "./cmd/harness-lab")
}

// Options shapes one service process. The zero value runs the service on
// the base configuration file and the harness's own variables alone, which
// put its data directory and its skills' cache in the test's temporary
// directories.
type Options struct {
	// Env appends further KEY=VALUE overrides, applied last.
	Env []string
}

// Service is one running service process: its address, its captured
// output, and its exit.
type Service struct {
	*processtest.Process
	addr   string
	client *webtest.Client
}

// Start runs the service with opts and returns once it is live: Launch
// then Ready.
func Start(t testing.TB, opts Options) *Service {
	t.Helper()
	return Launch(t, opts).Ready(t)
}

// Launch runs the service with opts on a reserved loopback port and returns
// without waiting, so a test can start several processes at once; Ready
// waits for one.
func Launch(t testing.TB, opts Options) *Service {
	t.Helper()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(processtest.FreePort(t)))
	s := &Service{addr: addr, client: webtest.NewClient("http://" + addr)}
	s.Process = processtest.Launch(t, environment(t, opts, addr)...)
	return s
}

// Ready waits until the service's liveness probe answers, failing the test
// with the captured output if the process exits or the failsafe elapses
// first. The server is alone in the top layer of the service's graph, so a
// live probe means every node beneath it started.
func (s *Service) Ready(t testing.TB) *Service {
	t.Helper()
	s.Await(t, "liveness", func() bool { return webtest.Live(s.URL()) })
	return s
}

// Run runs the service once with opts on a reserved loopback port, waits
// for it to exit, and returns its stdout, stderr, and exit code apart: the
// shape of a case whose service is expected to exit on its own.
func Run(t testing.TB, opts Options) processtest.Result {
	t.Helper()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(processtest.FreePort(t)))
	return processtest.Run(t, processtest.Cmd{Env: environment(t, opts, addr)})
}

func environment(t testing.TB, opts Options, addr string) []string {
	host, port, _ := net.SplitHostPort(addr)
	env := []string{
		"LAB_ENV=",
		"LAB_LOG_LEVEL=debug",
		"LAB_LOG_FORMAT=text",
		"LAB_SERVER_HOST=" + host,
		"LAB_SERVER_PORT=" + port,
		"LAB_DATA_DIR=" + filepath.Join(t.TempDir(), "data"),
		"LAB_SKILLS_CACHE=" + filepath.Join(t.TempDir(), "skills"),
	}
	return append(env, opts.Env...)
}

// Addr is the service's address, host:port.
func (s *Service) Addr() string { return s.addr }

// URL is the service's base URL.
func (s *Service) URL() string { return "http://" + s.addr }

// Client returns the client bound to the service, one per process so its
// connection is reused across calls.
func (s *Service) Client() *webtest.Client { return s.client }

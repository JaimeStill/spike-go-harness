package app_test

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config/configtest"
)

var moduleScript = regexp.MustCompile(`<script[^>]*type="module"[^>]*src="([^"]+\.js)"`)

func TestRun_ServesClientFromBinary(t *testing.T) {
	r := start(t, configtest.Config(t))
	addr := waitForReady(t, r.log)

	for _, path := range []string{"/", "/sessions/deep-link"} {
		code, header, body := get(t, addr, path)
		if code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, code)
		}
		if got := header.Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
			t.Errorf("GET %s Content-Type = %q, want text/html", path, got)
		}
		if !strings.Contains(body, "<title>harness-lab</title>") {
			t.Errorf("GET %s body carries no harness-lab title:\n%s", path, body)
		}
	}

	_, _, shell := get(t, addr, "/")
	m := moduleScript.FindStringSubmatch(shell)
	if m == nil {
		t.Fatalf("the shell names no module script:\n%s", shell)
	}
	asset := m[1]
	if !strings.HasPrefix(asset, "/") {
		asset = "/" + asset
	}
	code, header, body := get(t, addr, asset)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", asset, code)
	}
	if got := header.Get("Content-Type"); !strings.Contains(got, "javascript") {
		t.Errorf("GET %s Content-Type = %q, want JavaScript", asset, got)
	}
	if body == "" {
		t.Errorf("GET %s answered an empty body", asset)
	}
}

func send(t *testing.T, method, addr, path string, header map[string]string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, fmt.Sprintf("http://%s%s", addr, path), strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestRun_RefusesCrossOriginWrites(t *testing.T) {
	r := start(t, configtest.Config(t))
	addr := waitForReady(t, r.log)

	refused := map[string]map[string]string{
		"cross-site fetch":    {"Sec-Fetch-Site": "cross-site"},
		"same-site fetch":     {"Sec-Fetch-Site": "same-site"},
		"foreign origin":      {"Origin": "http://attacker.example"},
		"foreign origin port": {"Origin": "http://127.0.0.1:1"},
	}
	for name, header := range refused {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			t.Run(name+" "+method, func(t *testing.T) {
				if code := send(t, method, addr, "/api/sessions", header); code != http.StatusForbidden {
					t.Errorf("%s /api/sessions = %d, want 403", method, code)
				}
			})
		}
	}

	allowed := map[string]map[string]string{
		"same-origin fetch": {"Sec-Fetch-Site": "same-origin"},
		"own origin":        {"Origin": "http://" + addr},
		"no browser header": {},
	}
	for name, header := range allowed {
		t.Run(name, func(t *testing.T) {
			if code := send(t, http.MethodPost, addr, "/api/sessions", header); code != http.StatusCreated {
				t.Errorf("POST /api/sessions = %d, want 201, past the cross-origin check", code)
			}
		})
	}

	t.Run("cross-site read", func(t *testing.T) {
		if code := send(t, http.MethodGet, addr, "/", map[string]string{"Sec-Fetch-Site": "cross-site"}); code != http.StatusOK {
			t.Errorf("GET / = %d, want 200", code)
		}
	})
}

func TestRun_DefaultHostBindsLoopback(t *testing.T) {
	cfg := &config.Config{}
	cfg.Server.Port = new(int)
	cfg.Data.Dir = filepath.Join(t.TempDir(), "data")
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("ready addr %q: %v", addr, err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		t.Errorf("bound host = %q, want a loopback address", host)
	}
}

func dataMode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

func TestRun_CreatesDataDirRestricted(t *testing.T) {
	cfg := configtest.Config(t)
	cfg.Data.Dir = filepath.Join(t.TempDir(), "state", "data")

	r := start(t, cfg)
	waitForReady(t, r.log)
	if got := dataMode(t, cfg.Data.Dir); got != 0o700 {
		t.Errorf("data directory mode = %v, want 0700", got)
	}
}

func TestRun_RestrictsExistingDataDir(t *testing.T) {
	cfg := configtest.Config(t)
	if err := os.Mkdir(cfg.Data.Dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(cfg.Data.Dir, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	r := start(t, cfg)
	waitForReady(t, r.log)
	if got := dataMode(t, cfg.Data.Dir); got != 0o700 {
		t.Errorf("data directory mode = %v, want 0700", got)
	}
}

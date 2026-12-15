package configtest

import (
	"path/filepath"
	"testing"

	"github.com/standards-lab/go-core/logging"

	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

// Config returns a finalized Config whose composition performs no I/O: the
// server on a loopback ephemeral port, debug logging so requests leave
// records, and the data directory and the skills' cache in t's temporary
// directories. The empty prefix disables environment overrides.
func Config(t *testing.T) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = new(int)
	cfg.Log.Level = logging.LevelDebug
	cfg.Data.Dir = filepath.Join(t.TempDir(), "data")
	cfg.Skills.Cache = filepath.Join(t.TempDir(), "skills")
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("finalize hermetic config: %v", err)
	}
	return cfg
}

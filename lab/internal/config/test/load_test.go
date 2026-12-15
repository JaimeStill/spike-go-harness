package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

func inDir(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	t.Chdir(dir)
	t.Setenv("LAB_ENV", "")
	t.Setenv("LAB_SHUTDOWN_TIMEOUT", "")
}

func TestLoad_ShutdownTimeoutIsTopLevelKey(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{"shutdown_timeout": "3s"}`})

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 3*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 3s from the file", got)
	}
}

func TestLoad_ShutdownTimeoutDefaultsTo10s(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{}`})

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 10*time.Second {
		t.Errorf("ShutdownTimeout = %s, want the 10s default", got)
	}
}

func TestLoad_EnvOverridesFileShutdownTimeout(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{"shutdown_timeout": "3s"}`})
	t.Setenv("LAB_SHUTDOWN_TIMEOUT", "4s")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 4*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 4s from LAB_SHUTDOWN_TIMEOUT", got)
	}
}

func TestLoad_OverlayShutdownTimeout(t *testing.T) {
	cases := map[string]struct {
		overlay string
		want    time.Duration
	}{
		"overlay sets it":   {`{"shutdown_timeout": "7s"}`, 7 * time.Second},
		"overlay leaves it": {`{"log": {"level": "debug"}}`, 3 * time.Second},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			inDir(t, map[string]string{
				"config.json":      `{"shutdown_timeout": "3s"}`,
				"config.test.json": tc.overlay,
			})
			t.Setenv("LAB_ENV", "test")

			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.ShutdownTimeout.Duration(); got != tc.want {
				t.Errorf("ShutdownTimeout = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestLoad_RejectsUnknownTopLevelKeys(t *testing.T) {
	for _, key := range []string{"Config", "Env"} {
		t.Run(key, func(t *testing.T) {
			inDir(t, map[string]string{"config.json": `{"` + key + `": {}}`})

			_, err := config.Load()
			if err == nil {
				t.Fatalf("Load accepted a %q key", key)
			}
			if want := `unknown field "` + key + `"`; !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want %s", err, want)
			}
		})
	}
}

func TestLoad_SkillsFromTheFile(t *testing.T) {
	inDir(t, map[string]string{"config.json": `{"skills": {"cache": "/cache", "sources": [{"name": "kitchen", "vendor": "acme", "dir": "/kitchen"}]}}`})
	t.Setenv("LAB_SKILLS_CACHE", "")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []config.SkillSource{{Name: "kitchen", Vendor: "acme", Dir: "/kitchen"}}
	if cfg.Skills.Cache != "/cache" || !slices.Equal(cfg.Skills.Sources, want) {
		t.Errorf("Skills = %+v, want the file's cache and source", cfg.Skills)
	}
}

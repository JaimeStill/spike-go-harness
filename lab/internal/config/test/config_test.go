package config_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	libconfig "github.com/standards-lab/go-core/config"
	"github.com/standards-lab/go-core/logging"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/compact"

	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

func TestConfig_MergeOverlaysSetFields(t *testing.T) {
	base := &config.Config{ShutdownTimeout: libconfig.Duration(10 * time.Second)}
	base.Log.Level = logging.LevelInfo
	base.Server.Host = "0.0.0.0"

	overlay := &config.Config{}
	overlay.Log.Level = logging.LevelDebug
	overlay.Server.Host = "127.0.0.1"

	base.Merge(overlay)

	if base.Log.Level != logging.LevelDebug {
		t.Errorf("Log.Level = %s, want debug", base.Log.Level)
	}
	if base.Server.Host != "127.0.0.1" {
		t.Errorf("Server.Host = %s, want 127.0.0.1", base.Server.Host)
	}
	if got := base.ShutdownTimeout.Duration(); got != 10*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 10s", got)
	}
}

func TestConfig_FinalizeDefaults(t *testing.T) {
	cfg := &config.Config{}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if got := cfg.ShutdownTimeout.Duration(); got != 10*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 10s", got)
	}
	if cfg.Log.Level != logging.LevelInfo {
		t.Errorf("Log.Level = %s, want info", cfg.Log.Level)
	}
	if got := cfg.Server.Addr(); got != "127.0.0.1:8080" {
		t.Errorf("Server.Addr() = %s, want 127.0.0.1:8080", got)
	}
	if cfg.Data.Dir != "data" {
		t.Errorf("Data.Dir = %q, want data", cfg.Data.Dir)
	}
}

func TestConfig_FinalizeReadsEnvUnderPrefix(t *testing.T) {
	t.Setenv("SVC_LOG_LEVEL", "debug")
	t.Setenv("SVC_SERVER_PORT", "9090")
	t.Setenv("LAB_LOG_LEVEL", "error")
	t.Setenv("LAB_SERVER_PORT", "7070")

	cfg := &config.Config{}
	if err := cfg.Finalize("svc"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if cfg.Log.Level != logging.LevelDebug {
		t.Errorf("Log.Level = %s, want debug from SVC_LOG_LEVEL", cfg.Log.Level)
	}
	if cfg.Server.Port == nil || *cfg.Server.Port != 9090 {
		t.Errorf("Server.Port = %v, want 9090 from SVC_SERVER_PORT", cfg.Server.Port)
	}
}

func TestConfig_FinalizeEnvOverrides(t *testing.T) {
	t.Setenv("LAB_SHUTDOWN_TIMEOUT", "30s")
	t.Setenv("LAB_LOG_LEVEL", "debug")
	t.Setenv("LAB_SERVER_PORT", "9090")

	cfg := &config.Config{}
	if err := cfg.Finalize("lab"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if got := cfg.ShutdownTimeout.Duration(); got != 30*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 30s", got)
	}
	if cfg.Log.Level != logging.LevelDebug {
		t.Errorf("Log.Level = %s, want debug", cfg.Log.Level)
	}
	if cfg.Server.Port == nil || *cfg.Server.Port != 9090 {
		t.Errorf("Server.Port = %v, want 9090", cfg.Server.Port)
	}
}

func TestConfig_FinalizeRejectsNonPositiveShutdownTimeout(t *testing.T) {
	for _, v := range []string{"-5s", "0s"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("LAB_SHUTDOWN_TIMEOUT", v)

			cfg := &config.Config{}
			err := cfg.Finalize("lab")
			if err == nil {
				t.Fatalf("Finalize accepted shutdown_timeout %s", v)
			}
			if !strings.Contains(err.Error(), "shutdown_timeout must be positive") {
				t.Errorf("error = %v, want \"shutdown_timeout must be positive\"", err)
			}
		})
	}
}

func TestConfig_FinalizeRejectsNonPositiveFileShutdownTimeout(t *testing.T) {
	cfg := &config.Config{ShutdownTimeout: libconfig.Duration(-time.Second)}
	err := cfg.Finalize("")
	if err == nil || !strings.Contains(err.Error(), "shutdown_timeout must be positive") {
		t.Errorf("Finalize = %v, want \"shutdown_timeout must be positive\"", err)
	}
}

func TestConfig_FinalizeRejectsUnparsableShutdownTimeout(t *testing.T) {
	t.Setenv("LAB_SHUTDOWN_TIMEOUT", "soon")

	cfg := &config.Config{}
	err := cfg.Finalize("lab")
	if err == nil {
		t.Fatal("Finalize accepted an unparsable LAB_SHUTDOWN_TIMEOUT")
	}
	if !strings.Contains(err.Error(), "LAB_SHUTDOWN_TIMEOUT") {
		t.Errorf("error = %v, want it to name LAB_SHUTDOWN_TIMEOUT", err)
	}
}

func TestConfig_FinalizeEmptyPrefixReadsNoShutdownOverride(t *testing.T) {
	t.Setenv("LAB_SHUTDOWN_TIMEOUT", "30s")
	t.Setenv("SHUTDOWN_TIMEOUT", "30s")

	cfg := &config.Config{ShutdownTimeout: libconfig.Duration(3 * time.Second)}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if got := cfg.ShutdownTimeout.Duration(); got != 3*time.Second {
		t.Errorf("ShutdownTimeout = %s, want the configured 3s", got)
	}
}

func TestConfig_MergeOverlayShutdownTimeoutReplacesBase(t *testing.T) {
	base := &config.Config{ShutdownTimeout: libconfig.Duration(10 * time.Second)}
	base.Merge(&config.Config{ShutdownTimeout: libconfig.Duration(3 * time.Second)})

	if got := base.ShutdownTimeout.Duration(); got != 3*time.Second {
		t.Errorf("ShutdownTimeout = %s, want the overlay's 3s", got)
	}
}

func TestConfig_FinalizeWrapsChildErrors(t *testing.T) {
	t.Setenv("LAB_LOG_LEVEL", "verbose")

	cfg := &config.Config{}
	err := cfg.Finalize("lab")
	if err == nil {
		t.Fatal("Finalize accepted an invalid log level")
	}
	if !strings.Contains(err.Error(), "log:") {
		t.Errorf("error = %v, want the log block wrap", err)
	}
}

func TestReads_FinalizeDefaults(t *testing.T) {
	cfg := &config.Config{}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if got := cfg.Reads.Limits(); got != (web.Limits{DefaultSize: 20, MaxSize: 100}) {
		t.Errorf("Reads.Limits() = %+v, want {20 100}", got)
	}
	if cfg.Reads.Env != (config.ReadsEnv{}) {
		t.Errorf("Reads.Env = %+v, want empty under the empty prefix", cfg.Reads.Env)
	}
}

func TestReads_MergeOverlaysSetFields(t *testing.T) {
	base := &config.Config{}
	base.Reads.DefaultSize = new(10)
	base.Reads.MaxSize = new(50)

	overlay := &config.Config{}
	overlay.Reads.MaxSize = new(200)

	base.Merge(overlay)

	if got := *base.Reads.MaxSize; got != 200 {
		t.Errorf("Reads.MaxSize = %d, want 200", got)
	}
	if got := *base.Reads.DefaultSize; got != 10 {
		t.Errorf("Reads.DefaultSize = %d, want 10", got)
	}
}

func TestReads_FinalizeEnvOverrides(t *testing.T) {
	t.Setenv("LAB_READS_DEFAULT_SIZE", "25")
	t.Setenv("LAB_READS_MAX_SIZE", "250")

	cfg := &config.Config{}
	if err := cfg.Finalize("lab"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	if got := cfg.Reads.Limits(); got != (web.Limits{DefaultSize: 25, MaxSize: 250}) {
		t.Errorf("Reads.Limits() = %+v, want {25 250}", got)
	}
	want := config.ReadsEnv{DefaultSize: "LAB_READS_DEFAULT_SIZE", MaxSize: "LAB_READS_MAX_SIZE"}
	if cfg.Reads.Env != want {
		t.Errorf("Reads.Env = %+v, want %+v", cfg.Reads.Env, want)
	}
}

func TestReads_FinalizeRejectsInvalidPolicy(t *testing.T) {
	cases := map[string]struct {
		defaultSize, maxSize string
		want                 string
	}{
		"default below one":    {"0", "100", "default_size"},
		"max below default":    {"20", "10", "max_size"},
		"default not a number": {"twenty", "100", "LAB_READS_DEFAULT_SIZE"},
		"max not a number":     {"20", "many", "LAB_READS_MAX_SIZE"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("LAB_READS_DEFAULT_SIZE", tc.defaultSize)
			t.Setenv("LAB_READS_MAX_SIZE", tc.maxSize)

			cfg := &config.Config{}
			err := cfg.Finalize("lab")
			if err == nil {
				t.Fatal("Finalize accepted an invalid reads policy")
			}
			if !strings.Contains(err.Error(), "reads:") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want the reads block wrap naming %s", err, tc.want)
			}
		})
	}
}

func TestConfig_FinalizeAcceptsLoopbackHosts(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "::1"} {
		t.Run(host, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Server.Host = host
			if err := cfg.Finalize(""); err != nil {
				t.Errorf("Finalize: %v", err)
			}
		})
	}
}

func TestConfig_FinalizeRefusesNonLoopbackHosts(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "::", "192.168.1.20", "localhost", "example.com"} {
		t.Run(host, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Server.Host = host
			err := cfg.Finalize("")
			if err == nil {
				t.Fatalf("Finalize accepted host %q", host)
			}
			if !strings.Contains(err.Error(), "loopback") {
				t.Errorf("error = %v, want it to name loopback", err)
			}
		})
	}
}

func TestConfig_FinalizeRefusesNonLoopbackHostFromEnv(t *testing.T) {
	t.Setenv("LAB_SERVER_HOST", "0.0.0.0")
	cfg := &config.Config{}
	if err := cfg.Finalize("lab"); err == nil {
		t.Fatal("Finalize accepted LAB_SERVER_HOST=0.0.0.0")
	}
}

func TestConfig_DataDirFromEnv(t *testing.T) {
	t.Setenv("LAB_DATA_DIR", "/var/lib/lab")
	cfg := &config.Config{}
	cfg.Data.Dir = "data"
	if err := cfg.Finalize("lab"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if cfg.Data.Dir != "/var/lib/lab" {
		t.Errorf("Data.Dir = %q, want /var/lib/lab from LAB_DATA_DIR", cfg.Data.Dir)
	}
	if cfg.Data.Env.Dir != "LAB_DATA_DIR" {
		t.Errorf("Data.Env.Dir = %q, want LAB_DATA_DIR", cfg.Data.Env.Dir)
	}
}

func TestConfig_MergeOverlaysDataDir(t *testing.T) {
	base := &config.Config{}
	base.Data.Dir = "data"
	overlay := &config.Config{}
	overlay.Data.Dir = "/srv/lab"
	base.Merge(overlay)
	if base.Data.Dir != "/srv/lab" {
		t.Errorf("Data.Dir = %q, want /srv/lab", base.Data.Dir)
	}
	base.Merge(&config.Config{})
	if base.Data.Dir != "/srv/lab" {
		t.Errorf("Data.Dir = %q after an unset overlay, want /srv/lab", base.Data.Dir)
	}
}

func TestConfig_ModelsFromEnv(t *testing.T) {
	t.Setenv("AI_AGENT_BASE_URL", "http://127.0.0.1:9000/v1")
	t.Setenv("AI_FRONTIER_BASE_URL", "https://gateway.example/frontier/v1")
	t.Setenv("AI_GATEWAY_TOKEN", "key")
	cfg := &config.Config{}
	if err := cfg.Finalize("lab"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if cfg.Models.Token != "key" {
		t.Errorf("Models.Token = %q, want key from AI_GATEWAY_TOKEN", cfg.Models.Token)
	}
	got := cfg.Models.Aliases()
	compacted := compact.Settings{Window: 131_072, Reserve: 16_384, Keep: 20_000}
	want := []config.Alias{
		{Name: "agent", BaseURL: "http://127.0.0.1:9000/v1", Compaction: compacted, IdleTimeout: 5 * time.Minute},
		{Name: "frontier", BaseURL: "https://gateway.example/frontier/v1", Images: true, Compaction: compacted, IdleTimeout: 10 * time.Minute},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Aliases() = %+v, want %+v", got, want)
	}
}

func TestConfig_ModelsWindowFromTheFileThenTheEnv(t *testing.T) {
	t.Setenv("AI_AGENT_BASE_URL", "http://127.0.0.1:9000/v1")
	t.Setenv("AI_FRONTIER_BASE_URL", "http://127.0.0.1:9001/v1")
	for _, name := range []string{"AI_AGENT_WINDOW", "AI_FRONTIER_WINDOW"} {
		t.Setenv(name, "")
	}
	load := func(t *testing.T, file string) (*config.Config, error) {
		t.Helper()
		inDir(t, map[string]string{"config.json": file, "config.test.json": `{"log": {"level": "debug"}}`})
		t.Setenv("LAB_ENV", "test")
		return config.Load()
	}
	windows := func(t *testing.T, file string) map[string]compact.Settings {
		t.Helper()
		cfg, err := load(t, file)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		out := map[string]compact.Settings{}
		for _, a := range cfg.Models.Aliases() {
			out[a.Name] = a.Compaction
		}
		return out
	}
	of := func(agent, frontier int) map[string]compact.Settings {
		return map[string]compact.Settings{
			"agent":    {Window: agent, Reserve: 16_384, Keep: 20_000},
			"frontier": {Window: frontier, Reserve: 16_384, Keep: 20_000},
		}
	}
	if got, want := windows(t, `{}`), of(131_072, 131_072); !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Compaction by default = %v, want %v", got, want)
	}
	set := `{"models": {"agent": {"window": 0}, "frontier": {"window": 200000}}}`
	if got, want := windows(t, set), of(0, 200_000); !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Compaction from a file = %v, want %v", got, want)
	}
	t.Setenv("AI_AGENT_WINDOW", "40000")
	t.Setenv("AI_FRONTIER_WINDOW", "0")
	if got, want := windows(t, set), of(40_000, 0); !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Compaction under the variables = %v, want %v", got, want)
	}

	for value, says := range map[string]string{
		"-1": "models: frontier.window", "16384": "models: frontier.window", "some": "models: AI_FRONTIER_WINDOW",
	} {
		t.Setenv("AI_FRONTIER_WINDOW", value)
		if _, err := load(t, set); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("Load with a window of %s = %v, want an error naming %s", value, err, says)
		}
	}
	t.Setenv("AI_FRONTIER_WINDOW", "16385")
	if _, err := load(t, set); err != nil {
		t.Errorf("Load with a window past the reserve = %v, want it taken", err)
	}
}

func TestConfig_ModelsEmptyPrefixReadsNoEnv(t *testing.T) {
	t.Setenv("AI_AGENT_BASE_URL", "http://127.0.0.1:9000/v1")
	t.Setenv("AI_GATEWAY_TOKEN", "key")
	cfg := &config.Config{}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if got := cfg.Models.Aliases(); len(got) != 0 || cfg.Models.Token != "" {
		t.Errorf("Aliases() = %+v and Token = %q, want none under the empty prefix", got, cfg.Models.Token)
	}
}

func TestConfig_ModelsImagesFromTheFileThenTheEnv(t *testing.T) {
	takes := func(t *testing.T, cfg *config.Config) map[string]bool {
		t.Helper()
		cfg.Models.Agent.BaseURL, cfg.Models.Frontier.BaseURL = "http://127.0.0.1:9000/v1", "http://127.0.0.1:9001/v1"
		if err := cfg.Finalize("lab"); err != nil {
			t.Fatalf("Finalize: %v", err)
		}
		out := map[string]bool{}
		for _, a := range cfg.Models.Aliases() {
			out[a.Name] = a.Images
		}
		return out
	}
	base := func() *config.Config {
		cfg, file := &config.Config{}, &config.Config{}
		if err := json.Unmarshal([]byte(`{"models": {"agent": {"images": true}, "frontier": {"images": false}}}`), file); err != nil {
			t.Fatal(err)
		}
		cfg.Merge(file)
		cfg.Merge(&config.Config{})
		return cfg
	}
	if got, want := takes(t, base()), map[string]bool{"agent": true, "frontier": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Images from a file = %v, want %v", got, want)
	}
	t.Setenv("AI_AGENT_IMAGES", "false")
	t.Setenv("AI_FRONTIER_IMAGES", "true")
	if got, want := takes(t, base()), map[string]bool{"agent": false, "frontier": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Images under the variables = %v, want %v", got, want)
	}
	t.Setenv("AI_FRONTIER_IMAGES", "some")
	if err := base().Finalize("lab"); err == nil || !strings.Contains(err.Error(), "models: AI_FRONTIER_IMAGES") {
		t.Errorf("Finalize = %v, want an error naming models: AI_FRONTIER_IMAGES", err)
	}
}

func TestConfig_ModelsAudioFromTheFileThenTheEnv(t *testing.T) {
	takes := func(t *testing.T, file string) map[string]bool {
		t.Helper()
		inDir(t, map[string]string{"config.json": file, "config.test.json": `{"log": {"level": "debug"}}`})
		t.Setenv("LAB_ENV", "test")
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		out := map[string]bool{}
		for _, a := range cfg.Models.Aliases() {
			out[a.Name] = a.Audio
		}
		return out
	}
	for _, name := range []string{"AI_AGENT_AUDIO", "AI_FRONTIER_AUDIO"} {
		t.Setenv(name, "")
	}
	t.Setenv("AI_AGENT_BASE_URL", "http://127.0.0.1:9000/v1")
	t.Setenv("AI_FRONTIER_BASE_URL", "http://127.0.0.1:9001/v1")
	if got, want := takes(t, `{}`), map[string]bool{"agent": false, "frontier": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Audio by default = %v, want %v", got, want)
	}
	set := `{"models": {"agent": {"audio": true}, "frontier": {"audio": true}}}`
	if got, want := takes(t, set), map[string]bool{"agent": true, "frontier": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Audio from a file = %v, want %v", got, want)
	}
	t.Setenv("AI_AGENT_AUDIO", "false")
	if got, want := takes(t, set), map[string]bool{"agent": false, "frontier": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Audio under AI_AGENT_AUDIO = %v, want %v", got, want)
	}
	t.Setenv("AI_FRONTIER_AUDIO", "false")
	if got, want := takes(t, set), map[string]bool{"agent": false, "frontier": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aliases' Audio under both variables = %v, want %v", got, want)
	}
	t.Setenv("AI_FRONTIER_AUDIO", "some")
	if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "models: AI_FRONTIER_AUDIO") {
		t.Errorf("Load = %v, want an error naming models: AI_FRONTIER_AUDIO", err)
	}
}

func TestConfig_CapabilityModelsFromTheFileThenTheEnv(t *testing.T) {
	for _, name := range []string{"AI_AGENT_BASE_URL", "AI_FRONTIER_BASE_URL", "AI_VISION_BASE_URL", "AI_AUDIO_BASE_URL"} {
		t.Setenv(name, "")
	}
	served := func(t *testing.T, file string) [2]string {
		t.Helper()
		inDir(t, map[string]string{"config.json": file, "config.test.json": `{"log": {"level": "debug"}}`})
		t.Setenv("LAB_ENV", "test")
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if aliases := cfg.Models.Aliases(); len(aliases) != 0 {
			t.Errorf("Aliases() = %+v, want no capability model among them", aliases)
		}
		return [2]string{cfg.Models.Vision.BaseURL, cfg.Models.Audio.BaseURL}
	}
	if got := served(t, `{}`); got != ([2]string{}) {
		t.Errorf("the capability models by default = %q, want none", got)
	}
	file := `{"models": {"vision": {"base_url": "http://127.0.0.1:9002/v1"}, "audio": {"base_url": "http://127.0.0.1:9003/v1"}}}`
	if got, want := served(t, file), [2]string{"http://127.0.0.1:9002/v1", "http://127.0.0.1:9003/v1"}; got != want {
		t.Errorf("the capability models from a file = %q, want %q", got, want)
	}
	t.Setenv("AI_VISION_BASE_URL", "http://127.0.0.1:9004/v1")
	t.Setenv("AI_AUDIO_BASE_URL", "http://127.0.0.1:9005/v1")
	if got, want := served(t, file), [2]string{"http://127.0.0.1:9004/v1", "http://127.0.0.1:9005/v1"}; got != want {
		t.Errorf("the capability models under the variables = %q, want %q", got, want)
	}
	for variable, key := range map[string]string{"AI_VISION_BASE_URL": "vision", "AI_AUDIO_BASE_URL": "audio"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(variable, "gateway/v1")
			if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "models: "+key+".base_url") {
				t.Errorf("Load = %v, want an error naming models: %s.base_url", err, key)
			}
		})
	}
}

func TestConfig_ModelsRefusesRelativeBaseURL(t *testing.T) {
	cfg := &config.Config{}
	cfg.Models.Frontier.BaseURL = "gateway/v1"
	err := cfg.Finalize("")
	if err == nil || !strings.Contains(err.Error(), "models: frontier.base_url") {
		t.Errorf("Finalize = %v, want an error naming models: frontier.base_url", err)
	}
}

func TestStore_FinalizeDefaultsToJSONL(t *testing.T) {
	cfg := &config.Config{}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if cfg.Store.Backend != config.BackendJSONL {
		t.Errorf("Store.Backend = %q, want %s", cfg.Store.Backend, config.BackendJSONL)
	}
	if cfg.Store.Env.Backend != "" || cfg.Store.Env.DSN != "" {
		t.Errorf("Store.Env = %+v, want no names under the empty prefix", cfg.Store.Env)
	}
}

func TestStore_FinalizeEnvOverrides(t *testing.T) {
	t.Setenv("LAB_STORE_BACKEND", "postgres")
	t.Setenv("LAB_STORE_DSN", "postgres://lab:secret@127.0.0.1:5447/harness?sslmode=disable")
	cfg := &config.Config{}
	cfg.Store.DSN = "postgres://file.example/other"
	if err := cfg.Finalize("lab"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if cfg.Store.Backend != config.BackendPostgres {
		t.Errorf("Store.Backend = %q, want postgres from LAB_STORE_BACKEND", cfg.Store.Backend)
	}
	if cfg.Store.Env.Backend != "LAB_STORE_BACKEND" || cfg.Store.Env.DSN != "LAB_STORE_DSN" {
		t.Errorf("Store.Env = %+v, want LAB_STORE_BACKEND and LAB_STORE_DSN", cfg.Store.Env)
	}
	db := cfg.Store.Database()
	if db.Host != "127.0.0.1" || db.Port == nil || *db.Port != 5447 || db.Name != "harness" ||
		db.User != "lab" || db.Password != "secret" || db.Options["sslmode"] != "disable" {
		t.Errorf("Store.Database() = %+v, want the DSN from LAB_STORE_DSN", db)
	}
	if !db.Finalized() {
		t.Error("Store.Database() isn't finalized")
	}
}

func TestStore_MergeOverlaysSetFields(t *testing.T) {
	base := &config.Config{}
	base.Store.Backend = "jsonl"
	overlay := &config.Config{}
	overlay.Store.Backend = "postgres"
	overlay.Store.DSN = "postgres://127.0.0.1/harness"
	base.Merge(overlay)
	base.Merge(&config.Config{})
	if base.Store.Backend != "postgres" || base.Store.DSN != "postgres://127.0.0.1/harness" {
		t.Errorf("Store = %+v, want the overlay's backend and dsn", base.Store)
	}
}

func TestStore_FinalizeRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, backend, dsn, want string
	}{
		{"an unknown backend", "sqlite", "", `store: backend "sqlite" is neither jsonl nor postgres`},
		{"postgres without a dsn", "postgres", "", "store: the postgres backend requires a dsn"},
		{"a dsn of another scheme", "postgres", "mysql://127.0.0.1/harness", "store: dsn: not a postgres:// or postgresql:// URL"},
		{"a dsn with no host", "postgres", "postgres:///harness", "store: dsn: names no host"},
		{"a dsn with no database", "postgres", "postgres://127.0.0.1", "store: dsn: database name required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Store.Backend = tc.backend
			cfg.Store.DSN = tc.dsn
			err := cfg.Finalize("")
			if err == nil || err.Error() != tc.want {
				t.Errorf("Finalize = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestStore_FinalizeKeepsThePasswordOutOfItsError(t *testing.T) {
	cfg := &config.Config{}
	cfg.Store.Backend = "postgres"
	cfg.Store.DSN = "postgres://lab:hunter2@127.0.0.1:99999x/harness"
	err := cfg.Finalize("")
	if err == nil {
		t.Fatal("Finalize accepted a DSN whose port isn't a number")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("Finalize = %v, which quotes the DSN's password", err)
	}
}

func TestSkills_NoneIsConfiguredByDefault(t *testing.T) {
	cfg := &config.Config{}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if !reflect.DeepEqual(cfg.Skills, config.SkillsConfig{}) {
		t.Errorf("Skills = %+v, want no cache, no source, and no variable's name", cfg.Skills)
	}
}

func TestSkills_MergeReplacesWhatIsSet(t *testing.T) {
	kitchen := []config.SkillSource{{Name: "kitchen", Vendor: "acme", Dir: "/kitchen"}}
	garden := []config.SkillSource{{Name: "garden", Dir: "/garden"}}
	for name, tc := range map[string]struct {
		overlay config.SkillsConfig
		want    config.SkillsConfig
	}{
		"nothing":      {config.SkillsConfig{}, config.SkillsConfig{Cache: "/cache", Sources: kitchen}},
		"both":         {config.SkillsConfig{Cache: "/other", Sources: garden}, config.SkillsConfig{Cache: "/other", Sources: garden}},
		"an empty one": {config.SkillsConfig{Sources: []config.SkillSource{}}, config.SkillsConfig{Cache: "/cache", Sources: []config.SkillSource{}}},
	} {
		t.Run(name, func(t *testing.T) {
			base := &config.Config{Skills: config.SkillsConfig{Cache: "/cache", Sources: kitchen}}
			base.Merge(&config.Config{Skills: tc.overlay})
			if !reflect.DeepEqual(base.Skills, tc.want) {
				t.Errorf("Skills = %+v, want %+v", base.Skills, tc.want)
			}
		})
	}
}

func TestSkills_FinalizeReadsTheCacheFromTheEnv(t *testing.T) {
	t.Setenv("LAB_SKILLS_CACHE", "/from/env")
	cfg := &config.Config{Skills: config.SkillsConfig{Cache: "/from/file"}}
	if err := cfg.Finalize("lab"); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if cfg.Skills.Cache != "/from/env" || cfg.Skills.Env.Cache != "LAB_SKILLS_CACHE" {
		t.Errorf("Skills = %+v, want the cache from LAB_SKILLS_CACHE", cfg.Skills)
	}
}

func TestSkills_FinalizeRefusesASourceWithNoDir(t *testing.T) {
	cfg := &config.Config{Skills: config.SkillsConfig{Sources: []config.SkillSource{{Name: "kitchen", Dir: "/kitchen"}, {Name: "garden"}}}}
	err := cfg.Finalize("")
	if want := `skills: sources[1], "garden", has no dir`; err == nil || err.Error() != want {
		t.Errorf("Finalize = %v, want %q", err, want)
	}
}

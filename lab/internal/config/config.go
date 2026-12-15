package config

import (
	"fmt"
	"net"

	libconfig "github.com/standards-lab/go-core/config"
	"github.com/standards-lab/go-core/lifecycle"
	"github.com/standards-lab/go-core/logging"
	"github.com/standards-lab/go-web-sdk"
)

const (
	envPrefix = "lab"
	loopback  = "127.0.0.1"
)

// Config is the service's root configuration: the library capability blocks
// plus the service-owned read policy, data directory, store backend, models,
// and skills. It embeds the lifecycle Coordinator's configuration by
// value and untagged, so its shutdown_timeout is a top-level key and
// ShutdownTimeout a promoted field; Config.Config is that lifecycle block,
// the one the composition root hands the Coordinator.
type Config struct {
	lifecycle.Config

	Log    logging.Config `json:"log"`
	Server web.Config     `json:"server"`
	Reads  ReadsConfig    `json:"reads"`
	Data   DataConfig     `json:"data"`
	Store  StoreConfig    `json:"store"`
	Models ModelsConfig   `json:"models"`
	Skills SkillsConfig   `json:"skills"`
}

// Merge overlays src's set fields onto the receiver, delegating each block
// to its own Merge.
func (c *Config) Merge(src *Config) {
	if src == nil {
		return
	}
	c.Config.Merge(&src.Config)
	c.Log.Merge(&src.Log)
	c.Server.Merge(&src.Server)
	c.Reads.Merge(&src.Reads)
	c.Data.Merge(&src.Data)
	c.Store.Merge(&src.Store)
	c.Models.Merge(&src.Models)
	c.Skills.Merge(&src.Skills)
}

// Finalize finalizes each block under the same prefix, the lifecycle block
// first, and validates. It satisfies the config package's Load contract.
// The lifecycle block's error returns as it is, unlabelled, since it names
// its own key or variable: it applies the 10s default shutdown timeout,
// reads <PREFIX>_SHUTDOWN_TIMEOUT, and rejects a non-positive timeout, on
// which the lifecycle coordinator panics. An empty prefix composes empty
// variable names, which read as no override, so it disables every
// environment override; tests use this hermetic form. The server's host
// defaults to 127.0.0.1, and a host that isn't a loopback IP address fails
// the finalize: the lab binds loopback only.
func (c *Config) Finalize(envPrefix string) error {
	if err := c.Config.Finalize(envPrefix); err != nil {
		return err
	}
	if err := c.Log.Finalize(envPrefix); err != nil {
		return fmt.Errorf("log: %w", err)
	}
	if c.Server.Host == "" {
		c.Server.Host = loopback
	}
	if err := c.Server.Finalize(envPrefix); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	if ip := net.ParseIP(c.Server.Host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("server: host %q is not a loopback address; the lab binds loopback only, such as %s", c.Server.Host, loopback)
	}
	if err := c.Reads.Finalize(envPrefix); err != nil {
		return fmt.Errorf("reads: %w", err)
	}
	if err := c.Data.Finalize(envPrefix); err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if err := c.Store.Finalize(envPrefix); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := c.Models.Finalize(envPrefix); err != nil {
		return fmt.Errorf("models: %w", err)
	}
	if err := c.Skills.Finalize(envPrefix); err != nil {
		return fmt.Errorf("skills: %w", err)
	}
	return nil
}

// Load reads the layered configuration files and finalizes the result under
// the service's env prefix.
func Load() (*Config, error) {
	return libconfig.Load[Config](libconfig.Options{
		EnvPrefix: envPrefix,
	})
}

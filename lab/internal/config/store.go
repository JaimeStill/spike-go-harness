package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"

	libconfig "github.com/standards-lab/go-core/config"
	"github.com/standards-lab/go-database"
)

// The backends the store block chooses between.
const (
	BackendJSONL    = "jsonl"
	BackendPostgres = "postgres"
)

// StoreConfig chooses the backend the lab's streams are stored in, once
// per process: Backend, "jsonl" when unset, keeps them in JSONL files under
// the data directory, and "postgres" in the PostgreSQL database DSN names,
// a postgres:// or postgresql:// URL with its host and database name.
type StoreConfig struct {
	Backend string `json:"backend"`
	DSN     string `json:"dsn"`
	// Env records the environment-variable names Finalize composed and read.
	Env StoreEnv `json:"-"`

	database database.Config
}

// StoreEnv holds the environment-variable names of the store block.
type StoreEnv struct {
	Backend string
	DSN     string
}

// Merge overlays src's set fields onto the receiver.
func (c *StoreConfig) Merge(src *StoreConfig) {
	if src == nil {
		return
	}
	if src.Backend != "" {
		c.Backend = src.Backend
	}
	if src.DSN != "" {
		c.DSN = src.DSN
	}
}

// Finalize applies the default backend, reads the block's environment
// overrides, <PREFIX>_STORE_BACKEND and <PREFIX>_STORE_DSN, and validates:
// a backend other than jsonl or postgres is an error, and so is postgres
// with a DSN that is missing or isn't a PostgreSQL URL with a host and a
// database name. An error never quotes the DSN, which may hold a password.
// An empty prefix composes empty names, which disable the overrides.
func (c *StoreConfig) Finalize(envPrefix string) error {
	if c.Backend == "" {
		c.Backend = BackendJSONL
	}
	c.Env.Backend = libconfig.EnvName(envPrefix, "store_backend")
	c.Env.DSN = libconfig.EnvName(envPrefix, "store_dsn")
	if v := os.Getenv(c.Env.Backend); v != "" {
		c.Backend = v
	}
	if v := os.Getenv(c.Env.DSN); v != "" {
		c.DSN = v
	}
	switch c.Backend {
	case BackendJSONL:
		return nil
	case BackendPostgres:
		if c.DSN == "" {
			return errors.New("the postgres backend requires a dsn")
		}
		db, err := databaseConfig(c.DSN)
		if err != nil {
			return fmt.Errorf("dsn: %w", err)
		}
		c.database = db
		return nil
	default:
		return fmt.Errorf("backend %q is neither %s nor %s", c.Backend, BackendJSONL, BackendPostgres)
	}
}

// Database returns the finalized go-database configuration the postgres
// backend's DSN describes; it is the zero Config for the jsonl backend.
func (c StoreConfig) Database() database.Config { return c.database }

func databaseConfig(dsn string) (database.Config, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return database.Config{}, fmt.Errorf("not a URL: %w", err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return database.Config{}, errors.New("not a postgres:// or postgresql:// URL")
	}
	if u.Hostname() == "" {
		return database.Config{}, errors.New("names no host")
	}
	cfg := database.Config{Host: u.Hostname(), User: u.User.Username()}
	cfg.Password, _ = u.User.Password()
	if len(u.Path) > 1 {
		cfg.Name = u.Path[1:]
	}
	if p := u.Port(); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil {
			return database.Config{}, errors.New("its port isn't a number")
		}
		cfg.Port = &port
	}
	for k, v := range u.Query() {
		if cfg.Options == nil {
			cfg.Options = map[string]string{}
		}
		cfg.Options[k] = v[len(v)-1]
	}
	if err := cfg.Finalize(""); err != nil {
		return database.Config{}, err
	}
	return cfg, nil
}

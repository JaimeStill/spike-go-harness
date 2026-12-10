package config

import (
	"os"

	libconfig "github.com/standards-lab/go-core/config"
)

const defaultDataDir = "data"

// DataConfig is where the lab stores its data: Dir, the directory, relative
// to the working directory unless absolute, and "data" when unset.
type DataConfig struct {
	Dir string `json:"dir"`
	// Env records the environment-variable names Finalize composed and read.
	Env DataEnv `json:"-"`
}

// DataEnv holds the environment-variable names of the data block.
type DataEnv struct {
	Dir string
}

// Merge overlays src's set fields onto the receiver.
func (c *DataConfig) Merge(src *DataConfig) {
	if src == nil {
		return
	}
	if src.Dir != "" {
		c.Dir = src.Dir
	}
}

// Finalize applies the default and reads the block's environment override,
// <PREFIX>_DATA_DIR. An empty prefix composes an empty name, which disables
// the override. It returns no error; it satisfies the blocks' Finalize shape.
func (c *DataConfig) Finalize(envPrefix string) error {
	if c.Dir == "" {
		c.Dir = defaultDataDir
	}
	c.Env.Dir = libconfig.EnvName(envPrefix, "data_dir")
	if v := os.Getenv(c.Env.Dir); v != "" {
		c.Dir = v
	}
	return nil
}

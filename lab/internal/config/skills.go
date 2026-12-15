package config

import (
	"fmt"
	"os"
	"slices"

	libconfig "github.com/standards-lab/go-core/config"
)

// SkillsConfig is the skills the lab gives its sessions beyond the one it ships, and where it keeps
// the copies of those that aren't on disk. With none of it set, the lab reads no directory for skills.
type SkillsConfig struct {
	// Cache is the directory that holds the copies, for them alone, as skill.Options has it, relative to
	// the working directory unless absolute. Unset, it is the one that skill.Options gives the program.
	Cache string `json:"cache"`
	// Sources are the directories of skills, in the order the model reads them, after the lab's own.
	Sources []SkillSource `json:"sources"`
	// Env records the environment-variable names Finalize composed and read.
	Env SkillsEnv `json:"-"`
}

// SkillSource is a directory of skills. Name is the first part of each skill's full name, and Vendor
// says who the skills are from, both as skill.Named has them, Vendor optional. Dir is the directory,
// relative to the working directory unless absolute.
type SkillSource struct {
	Name   string `json:"name"`
	Vendor string `json:"vendor"`
	Dir    string `json:"dir"`
}

// SkillsEnv holds the environment-variable names of the skills block.
type SkillsEnv struct {
	Cache string
}

// Merge overlays src's set fields onto the receiver. Sources that are set, an empty list included,
// replace the receiver's whole.
func (c *SkillsConfig) Merge(src *SkillsConfig) {
	if src == nil {
		return
	}
	if src.Cache != "" {
		c.Cache = src.Cache
	}
	if src.Sources != nil {
		c.Sources = slices.Clone(src.Sources)
	}
}

// Finalize reads the block's environment override, <PREFIX>_SKILLS_CACHE, and validates: a source with
// no dir is an error. The sources come from the files alone. An empty prefix composes an empty name,
// which disables the override. Whether the names are allowed is skill.New's to say, and whether a
// directory is there is found out as each answer reads it.
func (c *SkillsConfig) Finalize(envPrefix string) error {
	c.Env.Cache = libconfig.EnvName(envPrefix, "skills_cache")
	if v := os.Getenv(c.Env.Cache); v != "" {
		c.Cache = v
	}
	for i, source := range c.Sources {
		if source.Dir == "" {
			return fmt.Errorf("sources[%d], %q, has no dir", i, source.Name)
		}
	}
	return nil
}

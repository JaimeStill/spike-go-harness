package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	libconfig "github.com/standards-lab/go-core/config"
)

// The model aliases a gateway answers, in the order the lab prefers them.
const (
	AliasAgent    = "agent"
	AliasFrontier = "frontier"
)

// TokenVariable names the environment variable that holds the gateway's key.
const TokenVariable = "AI_GATEWAY_TOKEN"

const (
	agentIdleTimeout    = 5 * time.Minute
	frontierIdleTimeout = 10 * time.Minute
)

// ModelsConfig is where the lab's model aliases are served: each alias's
// base URL, its API root ending in /v1, empty when the alias isn't
// configured, and the gateway's key, which is read from the environment
// alone and never from a file.
type ModelsConfig struct {
	Agent    ModelConfig `json:"agent"`
	Frontier ModelConfig `json:"frontier"`
	// Token is the gateway's key, from AI_GATEWAY_TOKEN; empty sends none.
	Token string `json:"-"`
	// Env records the environment-variable names Finalize composed and read.
	Env ModelsEnv `json:"-"`
}

// ModelConfig is one alias's endpoint, and whether its model takes images.
// Images is a pointer, so an unset one takes the alias's default: false for
// agent, true for frontier.
type ModelConfig struct {
	BaseURL string `json:"base_url"`
	Images  *bool  `json:"images"`
}

// ModelsEnv holds the environment-variable names of the models block.
type ModelsEnv struct {
	Agent          string
	AgentImages    string
	Frontier       string
	FrontierImages string
	Token          string
}

// Alias is a configured model alias: its name, which is also the model the
// lab asks for, its endpoint, whether the model takes images, and how long a
// stream may go silent.
type Alias struct {
	Name        string
	BaseURL     string
	Images      bool
	IdleTimeout time.Duration
}

// Merge overlays src's set fields onto the receiver.
func (c *ModelsConfig) Merge(src *ModelsConfig) {
	if src == nil {
		return
	}
	c.Agent.merge(src.Agent)
	c.Frontier.merge(src.Frontier)
}

func (c *ModelConfig) merge(src ModelConfig) {
	if src.BaseURL != "" {
		c.BaseURL = src.BaseURL
	}
	if src.Images != nil {
		c.Images = new(*src.Images)
	}
}

// Finalize applies the defaults, that frontier takes images and agent takes
// none, then reads the block's environment overrides: the variables the
// spike's live tests read, AI_AGENT_BASE_URL, AI_FRONTIER_BASE_URL, and
// AI_GATEWAY_TOKEN, and the booleans AI_AGENT_IMAGES and
// AI_FRONTIER_IMAGES. They carry no service prefix, since they name the
// gateway rather than the lab, but an empty prefix still disables them, so
// a hermetic config reads none. A base URL that isn't an absolute http or
// https URL is an error, as is an images variable that isn't a boolean.
func (c *ModelsConfig) Finalize(envPrefix string) error {
	if c.Agent.Images == nil {
		c.Agent.Images = new(false)
	}
	if c.Frontier.Images == nil {
		c.Frontier.Images = new(true)
	}
	if envPrefix != "" {
		c.Env = ModelsEnv{
			Agent:          "AI_AGENT_BASE_URL",
			AgentImages:    "AI_AGENT_IMAGES",
			Frontier:       "AI_FRONTIER_BASE_URL",
			FrontierImages: "AI_FRONTIER_IMAGES",
			Token:          TokenVariable,
		}
		if v := os.Getenv(c.Env.Agent); v != "" {
			c.Agent.BaseURL = v
		}
		if v := os.Getenv(c.Env.Frontier); v != "" {
			c.Frontier.BaseURL = v
		}
		if err := libconfig.SetFromEnv(&c.Agent.Images, c.Env.AgentImages, strconv.ParseBool); err != nil {
			return err
		}
		if err := libconfig.SetFromEnv(&c.Frontier.Images, c.Env.FrontierImages, strconv.ParseBool); err != nil {
			return err
		}
		c.Token = os.Getenv(c.Env.Token)
	}
	for _, a := range []struct{ name, base string }{{AliasAgent, c.Agent.BaseURL}, {AliasFrontier, c.Frontier.BaseURL}} {
		if a.base == "" {
			continue
		}
		u, err := url.Parse(a.base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s.base_url %q is not an absolute http or https URL", a.name, a.base)
		}
	}
	return nil
}

// Aliases returns the configured aliases of a finalized block, agent first,
// each with whether its model takes images and its stream idle timeout: 5
// minutes for agent and 10 for frontier.
func (c *ModelsConfig) Aliases() []Alias {
	var out []Alias
	if c.Agent.BaseURL != "" {
		out = append(out, Alias{Name: AliasAgent, BaseURL: c.Agent.BaseURL, Images: *c.Agent.Images, IdleTimeout: agentIdleTimeout})
	}
	if c.Frontier.BaseURL != "" {
		out = append(out, Alias{Name: AliasFrontier, BaseURL: c.Frontier.BaseURL, Images: *c.Frontier.Images, IdleTimeout: frontierIdleTimeout})
	}
	return out
}

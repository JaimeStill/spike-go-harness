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

// The capability models a gateway answers, which the lab hands media to and no
// session's settings may name.
const (
	CapabilityVision = "vision"
	CapabilityAudio  = "audio"
)

// TokenVariable names the environment variable that holds the gateway's key.
const TokenVariable = "AI_GATEWAY_TOKEN"

const (
	agentIdleTimeout    = 5 * time.Minute
	frontierIdleTimeout = 10 * time.Minute
)

// ModelsConfig is where the lab's model aliases and its capability models are
// served: each one's base URL, its API root ending in /v1, empty when it
// isn't configured, and the gateway's key, which is read from the
// environment alone and never from a file.
type ModelsConfig struct {
	Agent    ModelConfig `json:"agent"`
	Frontier ModelConfig `json:"frontier"`
	// Vision is the model that describes the images of a session whose alias takes none.
	Vision CapabilityConfig `json:"vision"`
	// Audio is the model that transcribes the audio clips of a session whose alias takes none.
	Audio CapabilityConfig `json:"audio"`
	// Token is the gateway's key, from AI_GATEWAY_TOKEN; empty sends none.
	Token string `json:"-"`
	// Env records the environment-variable names Finalize composed and read.
	Env ModelsEnv `json:"-"`
}

// ModelConfig is one alias's endpoint, and whether its model takes images and
// audio clips. Images and Audio are pointers, so an unset one takes the
// alias's default: images are false for agent and true for frontier, and
// audio is false for both.
type ModelConfig struct {
	BaseURL string `json:"base_url"`
	Images  *bool  `json:"images"`
	Audio   *bool  `json:"audio"`
}

// CapabilityConfig is one capability model's endpoint.
type CapabilityConfig struct {
	BaseURL string `json:"base_url"`
}

// ModelsEnv holds the environment-variable names of the models block.
type ModelsEnv struct {
	Agent          string
	AgentImages    string
	AgentAudio     string
	Frontier       string
	FrontierImages string
	FrontierAudio  string
	Vision         string
	Audio          string
	Token          string
}

// Alias is a configured model alias: its name, which is also the model the
// lab asks for, its endpoint, whether the model takes images and audio clips,
// and how long a stream may go silent.
type Alias struct {
	Name        string
	BaseURL     string
	Images      bool
	Audio       bool
	IdleTimeout time.Duration
}

// Merge overlays src's set fields onto the receiver.
func (c *ModelsConfig) Merge(src *ModelsConfig) {
	if src == nil {
		return
	}
	c.Agent.merge(src.Agent)
	c.Frontier.merge(src.Frontier)
	c.Vision.merge(src.Vision)
	c.Audio.merge(src.Audio)
}

func (c *ModelConfig) merge(src ModelConfig) {
	if src.BaseURL != "" {
		c.BaseURL = src.BaseURL
	}
	if src.Images != nil {
		c.Images = new(*src.Images)
	}
	if src.Audio != nil {
		c.Audio = new(*src.Audio)
	}
}

func (c *CapabilityConfig) merge(src CapabilityConfig) {
	if src.BaseURL != "" {
		c.BaseURL = src.BaseURL
	}
}

// Finalize applies the defaults, that frontier takes images, agent takes
// none, and neither takes audio clips, then reads the block's environment
// overrides: the variables the spike's live tests read, AI_AGENT_BASE_URL,
// AI_FRONTIER_BASE_URL, and AI_GATEWAY_TOKEN; AI_VISION_BASE_URL and
// AI_AUDIO_BASE_URL, the capability models' base URLs; and the booleans
// AI_AGENT_IMAGES, AI_AGENT_AUDIO, AI_FRONTIER_IMAGES, and
// AI_FRONTIER_AUDIO. They carry no service prefix, since they name the
// gateway rather than the lab, but an empty prefix still disables them, so
// a hermetic config reads none. A base URL that isn't an absolute http or
// https URL is an error, as is an images or an audio variable that isn't a
// boolean.
func (c *ModelsConfig) Finalize(envPrefix string) error {
	if c.Agent.Images == nil {
		c.Agent.Images = new(false)
	}
	if c.Agent.Audio == nil {
		c.Agent.Audio = new(false)
	}
	if c.Frontier.Images == nil {
		c.Frontier.Images = new(true)
	}
	if c.Frontier.Audio == nil {
		c.Frontier.Audio = new(false)
	}
	if envPrefix != "" {
		c.Env = ModelsEnv{
			Agent:          "AI_AGENT_BASE_URL",
			AgentImages:    "AI_AGENT_IMAGES",
			AgentAudio:     "AI_AGENT_AUDIO",
			Frontier:       "AI_FRONTIER_BASE_URL",
			FrontierImages: "AI_FRONTIER_IMAGES",
			FrontierAudio:  "AI_FRONTIER_AUDIO",
			Vision:         "AI_VISION_BASE_URL",
			Audio:          "AI_AUDIO_BASE_URL",
			Token:          TokenVariable,
		}
		for _, o := range []struct {
			base *string
			name string
		}{
			{&c.Agent.BaseURL, c.Env.Agent}, {&c.Frontier.BaseURL, c.Env.Frontier},
			{&c.Vision.BaseURL, c.Env.Vision}, {&c.Audio.BaseURL, c.Env.Audio},
		} {
			if v := os.Getenv(o.name); v != "" {
				*o.base = v
			}
		}
		for _, o := range []struct {
			takes **bool
			name  string
		}{
			{&c.Agent.Images, c.Env.AgentImages}, {&c.Agent.Audio, c.Env.AgentAudio},
			{&c.Frontier.Images, c.Env.FrontierImages}, {&c.Frontier.Audio, c.Env.FrontierAudio},
		} {
			if err := libconfig.SetFromEnv(o.takes, o.name, strconv.ParseBool); err != nil {
				return err
			}
		}
		c.Token = os.Getenv(c.Env.Token)
	}
	for _, a := range []struct{ name, base string }{
		{AliasAgent, c.Agent.BaseURL}, {AliasFrontier, c.Frontier.BaseURL},
		{CapabilityVision, c.Vision.BaseURL}, {CapabilityAudio, c.Audio.BaseURL},
	} {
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
// each with whether its model takes images and audio clips and its stream
// idle timeout: 5 minutes for agent and 10 for frontier. The capability
// models aren't among them.
func (c *ModelsConfig) Aliases() []Alias {
	var out []Alias
	if c.Agent.BaseURL != "" {
		out = append(out, Alias{Name: AliasAgent, BaseURL: c.Agent.BaseURL, Images: *c.Agent.Images, Audio: *c.Agent.Audio, IdleTimeout: agentIdleTimeout})
	}
	if c.Frontier.BaseURL != "" {
		out = append(out, Alias{Name: AliasFrontier, BaseURL: c.Frontier.BaseURL, Images: *c.Frontier.Images, Audio: *c.Frontier.Audio, IdleTimeout: frontierIdleTimeout})
	}
	return out
}

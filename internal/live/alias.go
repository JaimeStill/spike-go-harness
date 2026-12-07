package live

import (
	"fmt"
	"strings"
	"time"
)

// Alias is a model gateway's name for a model the live tests call.
type Alias string

const (
	// Agent is the organization's own agent model, which overflows to Azure when its row is down.
	Agent Alias = "agent"
	// Frontier is the model on Azure, whose every request spends credit.
	Frontier Alias = "frontier"
)

const (
	// AgentIdleTimeout is the ai.Options.StreamIdleTimeout of Agent's clients.
	AgentIdleTimeout = 5 * time.Minute
	// FrontierIdleTimeout is the ai.Options.StreamIdleTimeout of Frontier's clients.
	FrontierIdleTimeout = 10 * time.Minute

	// MaxOutputTokens is the highest output limit a request to either alias may set.
	MaxOutputTokens = 1024
	// MaxFrontierRequests is the most requests ever sent to Frontier, across every run.
	MaxFrontierRequests = 100

	// TokenVariable names the environment variable that holds the gateway's key.
	TokenVariable = "AI_GATEWAY_TOKEN"
)

// Variable names the environment variable that holds the alias's base URL.
func (a Alias) Variable() string {
	return "AI_" + strings.ToUpper(string(a)) + "_BASE_URL"
}

// IdleTimeout returns the alias's stream idle timeout. It panics on an unknown alias.
func (a Alias) IdleTimeout() time.Duration {
	switch a {
	case Agent:
		return AgentIdleTimeout
	case Frontier:
		return FrontierIdleTimeout
	}
	panic(fmt.Sprintf("live: unknown alias %q", a))
}

package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/lifecycle"
	"github.com/standards-lab/go-core/logging"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/datadir"
)

func defineInfrastructure(g *graph.Graph, n *Nodes) {
	n.LifecycleConfig = g.Define("lifecycle config", n.newLifecycleConfig)
	n.Logger = g.Define("logger", n.newLogger)
	n.Data = g.Define("data", n.newData)
	n.Tools = g.Define("tools", n.newTools)
	n.Chat = g.Define("chat", n.newChat)
}

// program is the lab's program name, which places its sessions' scratch at
// agent/harness-lab in the home directory.
const program = "harness-lab"

// rules are the lab's own rules, which decide the calls no stored rule
// matches: a person decides every command.
var rules = policy.Rules{{Tool: "run_command", Effect: policy.Ask}}

// Tools are the tools an answer is given, built once at startup: Offline
// for an answer without the network, Online for one with it.
type Tools struct {
	Offline []tool.Source
	Online  []tool.Source
}

// newTools builds the toolkit twice, the network off and on, restricting
// the lab's data directory. Where the kernel can't hold a command to the
// permissions, the answers get the file tools alone, and the log says why.
func (n *Nodes) newTools(s *graph.Scope) (Tools, error) {
	data, err := filepath.Abs(s.Use(n.Data).Path)
	if err != nil {
		return Tools{}, fmt.Errorf("the data directory: %w", err)
	}
	offline, missing, err := toolsWith(data, false)
	if err != nil {
		return Tools{}, err
	}
	online, _, err := toolsWith(data, true)
	if err != nil {
		return Tools{}, err
	}
	if missing != nil {
		s.Use(n.Logger).Warn("the answers have no command tool", "error", missing)
	}
	return Tools{Offline: []tool.Source{offline}, Online: []tool.Source{online}}, nil
}

// toolsWith returns the toolkit's tools with the network as network says
// and data restricted, and why the command tool is missing when it is.
func toolsWith(data string, network bool) (tools tool.List, missing, err error) {
	kit, err := toolkit.New(toolkit.Permissions{Restrict: []string{data}, Network: network})
	if err != nil {
		return nil, nil, err
	}
	tools = kit.Files()
	command, missing := kit.Command()
	if missing == nil {
		tools = append(tools, command)
	}
	return tools, missing, nil
}

func (n *Nodes) newLifecycleConfig(s *graph.Scope) (lifecycle.Config, error) {
	return s.Use(n.Config).Config, nil
}

func (n *Nodes) newLogger(s *graph.Scope) (*slog.Logger, error) {
	return logging.New(s.Use(n.Writer), s.Use(n.Config).Log), nil
}

func (n *Nodes) newData(s *graph.Scope) (*datadir.Dir, error) {
	return &datadir.Dir{Path: s.Use(n.Config).Data.Dir}, nil
}

func (n *Nodes) newChat(s *graph.Scope) (*chat.Service, error) {
	cfg := s.Use(n.Config)
	var models []chat.Model
	for _, alias := range cfg.Models.Aliases() {
		client, err := ai.New(alias.BaseURL, &http.Client{}, completions.New(completions.Options{}), ai.Options{
			Token:             gatewayToken(cfg.Models.Token),
			Retry:             ai.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
			StreamIdleTimeout: alias.IdleTimeout,
		})
		if err != nil {
			return nil, fmt.Errorf("model %s: %w", alias.Name, err)
		}
		models = append(models, chat.Model{Name: alias.Name, Client: client})
	}
	tools := s.Use(n.Tools)
	return &chat.Service{
		Dir:          s.Use(n.Data).Path,
		Program:      program,
		Tools:        tools.Offline,
		NetworkTools: tools.Online,
		Rules:        rules,
		Models:       models,
		Logger:       s.Use(n.Logger),
	}, nil
}

func gatewayToken(token string) ai.TokenSource {
	if token == "" {
		return nil
	}
	return func(context.Context) (string, error) { return token, nil }
}

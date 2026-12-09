package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/lifecycle"
	"github.com/standards-lab/go-core/logging"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/datadir"
)

func defineInfrastructure(g *graph.Graph, n *Nodes) {
	n.LifecycleConfig = g.Define("lifecycle config", n.newLifecycleConfig)
	n.Logger = g.Define("logger", n.newLogger)
	n.Data = g.Define("data", n.newData)
	n.Chat = g.Define("chat", n.newChat)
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
	return &chat.Service{Dir: s.Use(n.Data).Path, Models: models, Logger: s.Use(n.Logger)}, nil
}

func gatewayToken(token string) ai.TokenSource {
	if token == "" {
		return nil
	}
	return func(context.Context) (string, error) { return token, nil }
}

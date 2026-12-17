package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-core/lifecycle"
	"github.com/standards-lab/go-core/logging"
	"github.com/standards-lab/go-database"
	provider "github.com/standards-lab/go-database/postgres"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/migrate"
	dialect "github.com/standards-lab/sqlate/postgres"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/canvas"
	"github.com/JaimeStill/spike-go-harness/documents/palette"
	"github.com/JaimeStill/spike-go-harness/documents/slides"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/postgres"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/datadir"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
	"github.com/JaimeStill/spike-go-harness/lab/skills"
)

func defineInfrastructure(g *graph.Graph, n *Nodes) {
	n.LifecycleConfig = g.Define("lifecycle config", n.newLifecycleConfig)
	n.Logger = g.Define("logger", n.newLogger)
	n.Data = g.Define("data", n.newData)
	n.Database = g.Define("database", n.newDatabase)
	n.Streams = g.Define("streams", n.newStreams)
	n.Types = g.Define("types", n.newTypes)
	n.Tools = g.Define("tools", n.newTools)
	n.Skills = g.Define("skills", n.newSkills)
	n.Chat = g.Define("chat", n.newChat)
}

const program = "harness-lab"

var rules = policy.Rules{{Tool: "run_command", Effect: policy.Ask}}

var libraries = []string{"https://cdnjs.cloudflare.com/ajax/libs/"}

// Tools are the tools an answer is given, built once at startup: Offline
// for an answer without the network, Online for one with it, and Images, the
// image tool, besides either for one whose model takes images, or has them
// described to it.
type Tools struct {
	Offline []tool.Source
	Online  []tool.Source
	Images  []tool.Source
}

func (n *Nodes) newTools(s *graph.Scope) (Tools, error) {
	data, err := filepath.Abs(s.Use(n.Data).Path)
	if err != nil {
		return Tools{}, fmt.Errorf("the data directory: %w", err)
	}
	isolated, err := toolkit.New(toolkit.Permissions{Restrict: []string{data}})
	if err != nil {
		return Tools{}, err
	}
	networked, err := toolkit.New(toolkit.Permissions{Restrict: []string{data}, Network: true})
	if err != nil {
		return Tools{}, err
	}
	types := s.Use(n.Types)
	offline, missing := toolsOf(isolated, types)
	online, _ := toolsOf(networked, types)
	if missing != nil {
		s.Use(n.Logger).Warn("the answers have no command tool", "error", missing)
	}
	return Tools{
		Offline: []tool.Source{offline},
		Online:  []tool.Source{online},
		Images:  []tool.Source{tool.List{isolated.View()}},
	}, nil
}

func (n *Nodes) newTypes(*graph.Scope) (artifact.Types, error) {
	html, err := artifact.HTML(libraries)
	if err != nil {
		return artifact.Types{}, err
	}
	xhtml, err := artifact.XHTML(libraries)
	if err != nil {
		return artifact.Types{}, err
	}
	deck, err := slides.Type(palette.Colors{})
	if err != nil {
		return artifact.Types{}, err
	}
	board, err := canvas.Type(palette.Colors{})
	if err != nil {
		return artifact.Types{}, err
	}
	return artifact.NewTypes([]artifact.Type{html, xhtml, artifact.SVG(), deck, board})
}

func toolsOf(kit *toolkit.Toolkit, types artifact.Types) (tools tool.List, missing error) {
	tools = append(kit.Files(), kit.Artifacts(types)...)
	command, missing := kit.Command()
	if missing == nil {
		tools = append(tools, command)
	}
	return tools, missing
}

func (n *Nodes) newSkills(s *graph.Scope) (*skill.Library, error) {
	cfg := s.Use(n.Config).Skills
	cache := cfg.Cache
	if cache != "" {
		var err error
		if cache, err = filepath.Abs(cache); err != nil {
			return nil, fmt.Errorf("the skills' cache: %w", err)
		}
	}
	if err := checkCache(cache, s.Use(n.Data).Path); err != nil {
		return nil, err
	}
	sources := []skill.Named{{Name: program, Source: skill.FS(skills.Files())}}
	for _, source := range cfg.Sources {
		dir, err := filepath.Abs(source.Dir)
		if err != nil {
			return nil, fmt.Errorf("the skills' source %q: %w", source.Name, err)
		}
		sources = append(sources, skill.Named{Name: source.Name, Vendor: source.Vendor, Source: skill.Dir(dir)})
	}
	return skill.New(program, sources, skill.Options{Cache: cache, Report: chat.SkillReports(s.Use(n.Logger))})
}

func checkCache(cache, data string) error {
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return nil
		}
		cache = filepath.Join(dir, program, "skills")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("the skills' cache: %w", err)
	}
	if data, err = filepath.Abs(data); err != nil {
		return fmt.Errorf("the data directory: %w", err)
	}
	real := resolved(cache)
	for _, place := range append(toolkit.Credentials(), "~/agent", data) {
		if below, ok := strings.CutPrefix(place, "~/"); ok {
			place = filepath.Join(home, below)
		}
		if at := resolved(place); within(at, real) || within(real, at) {
			return fmt.Errorf("the skills' cache, %s, and %s, which is closed to commands, can't be one inside the other: "+
				"set skills.cache to a directory of its own", cache, place)
		}
	}
	return nil
}

func resolved(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolved(parent), filepath.Base(path))
}

func within(dir, path string) bool {
	rest, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rest)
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
		client, err := newClient(cfg.Models, alias)
		if err != nil {
			return nil, err
		}
		models = append(models, chat.Model{Name: alias.Name, Client: client, Images: alias.Images, Audio: alias.Audio, Compaction: alias.Compaction})
	}
	vision, err := newCapability(cfg.Models, config.CapabilityVision, cfg.Models.Vision)
	if err != nil {
		return nil, err
	}
	audio, err := newCapability(cfg.Models, config.CapabilityAudio, cfg.Models.Audio)
	if err != nil {
		return nil, err
	}
	tools := s.Use(n.Tools)
	return &chat.Service{
		Streams:      s.Use(n.Streams),
		Dir:          s.Use(n.Data).Path,
		Program:      program,
		Base:         apiBase,
		Tools:        tools.Offline,
		NetworkTools: tools.Online,
		ImageTools:   tools.Images,
		Skills:       s.Use(n.Skills),
		Types:        s.Use(n.Types),
		Rules:        rules,
		Models:       models,
		Media:        media.Models{Vision: vision, Audio: audio},
		Logger:       s.Use(n.Logger),
	}, nil
}

func newClient(cfg config.ModelsConfig, alias config.Alias) (*ai.Client, error) {
	client, err := ai.New(alias.BaseURL, &http.Client{}, completions.New(completions.Options{}), ai.Options{
		Token:             gatewayToken(cfg.Token),
		Retry:             ai.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
		StreamIdleTimeout: alias.IdleTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("model %s: %w", alias.Name, err)
	}
	return client, nil
}

func newCapability(cfg config.ModelsConfig, name string, c config.CapabilityConfig) (media.Model, error) {
	if c.BaseURL == "" {
		return media.Model{}, nil
	}
	client, err := newClient(cfg, config.Alias{Name: name, BaseURL: c.BaseURL})
	if err != nil {
		return media.Model{}, err
	}
	return media.Model{Client: client, Name: name}, nil
}

func gatewayToken(token string) ai.TokenSource {
	if token == "" {
		return nil
	}
	return func(context.Context) (string, error) { return token, nil }
}

func (n *Nodes) newDatabase(s *graph.Scope) (*database.DB, error) {
	return provider.New(s.Use(n.Config).Store.Database())
}

func (n *Nodes) newStreams(s *graph.Scope) (store.Streams, error) {
	switch backend := s.Use(n.Config).Store.Backend; backend {
	case config.BackendJSONL:
		return &jsonlStreams{dir: filepath.Join(s.Use(n.Data).Path, "store")}, nil
	case config.BackendPostgres:
		db := sqlate.Wrap(s.Use(n.Database).Conn(), dialect.Dialect{})
		set, err := postgres.Migrations()
		if err != nil {
			return nil, err
		}
		m, err := migrate.New(db, []migrate.Set{set}, migrate.Options{})
		if err != nil {
			return nil, err
		}
		return &postgresStreams{Streams: postgres.New(db), migrator: m}, nil
	default:
		panic(fmt.Sprintf("app: the store block's backend %q passed its Finalize", backend))
	}
}

type jsonlStreams struct {
	store.Streams
	dir string
	st  *jsonl.Store
}

func (j *jsonlStreams) Start(context.Context) error {
	st, err := jsonl.Open(j.dir)
	if err != nil {
		return err
	}
	j.st, j.Streams = st, st.Streams()
	return nil
}

func (j *jsonlStreams) Shutdown(context.Context) error {
	if j.st == nil {
		return nil
	}
	return j.st.Close()
}

type postgresStreams struct {
	*postgres.Streams
	migrator *migrate.Migrator
}

func (p *postgresStreams) Start(ctx context.Context) error {
	if err := p.migrator.Up(ctx); err != nil {
		return fmt.Errorf("applying the migrations: %w", err)
	}
	return nil
}

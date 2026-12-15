package app

import (
	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

func defineDomain(g *graph.Graph, n *Nodes) {}

const apiBase = "/api"

func mountAPI(s *graph.Scope, n *Nodes) *web.Group {
	g := web.NewGroup(apiBase)
	g.SetErrorWriter(web.NewErrorWriter(s.Use(n.Logger), chat.Problem))
	chat.Routes{
		Service: s.Use(n.Chat),
		Stream:  s.Use(n.Config).Server.EventStream(web.EventStreamOptions{}),
	}.Mount(g)
	return g
}

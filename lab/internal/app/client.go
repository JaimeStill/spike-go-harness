package app

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/standards-lab/go-core/graph"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/lab/client"
)

const (
	clientBase    = "/"
	clientTitle   = "harness-lab"
	clientAPIBase = apiBase + "/"
)

func defineClient(g *graph.Graph, n *Nodes) {
	n.Dist = g.Define("dist", newDist)
	n.Client = g.Define("client", n.newClient)
}

func newDist(*graph.Scope) (fs.FS, error) {
	return client.Dist(), nil
}

func (n *Nodes) newClient(s *graph.Scope) (http.Handler, error) {
	handler, err := web.NewClient(s.Use(n.Dist), client.Entry, web.ClientOptions{
		Base:           clientBase,
		Title:          clientTitle,
		RenderBlocking: client.RenderBlocking,
		Config: map[string]any{
			"apiBase":   clientAPIBase,
			"store":     s.Use(n.Config).Store.Backend,
			"libraries": libraries,
		},
	})
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", client.Policy)
		handler.ServeHTTP(w, r)
	}), nil
}

func mountClient(router *web.Router, s *graph.Scope, n *Nodes) {
	handler := s.Use(n.Client)
	if clientBase == "/" {
		router.SetNotFound(handler)
		return
	}
	router.Mount(web.NewHandlerModule(strings.TrimSuffix(clientBase, "/"), handler))
}

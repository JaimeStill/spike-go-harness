package tool

import "context"

// Source brings tools to an agent, such as the host's own tools or a server's.
type Source interface {
	// Tools returns the source's tools, or an error when they can't be read, as when the server
	// that offers them doesn't answer.
	Tools(ctx context.Context) ([]Tool, error)
}

// List is a fixed list of tools. It is a Source whose read never fails.
type List []Tool

// Tools returns the list's tools, in order, and a nil error.
func (l List) Tools(context.Context) ([]Tool, error) {
	return l, nil
}

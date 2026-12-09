package toolkit

import (
	"os"

	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func (t *Toolkit) limits(space *os.Root) (sandbox.Limits, error) {
	s, err := t.places.scope(tool.Call{Scratch: space})
	if err != nil {
		return sandbox.Limits{}, err
	}
	l := t.confine(s.closed)
	l.Space = s.path
	return l, nil
}

func (t *Toolkit) fixed() ([]string, error) {
	return t.confine(spots(t.places.restricted)).Fixed()
}

func (t *Toolkit) confine(closed []spot) sandbox.Limits {
	l := sandbox.Limits{Network: t.network}
	for _, c := range closed {
		l.Closed = append(l.Closed, sandbox.Place{Path: c.path, Info: c.info})
	}
	for _, w := range t.places.write {
		l.Write = append(l.Write, w.real)
	}
	return l
}

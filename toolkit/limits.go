package toolkit

import "github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"

func (t *Toolkit) limits(s *scope) sandbox.Limits {
	l := t.confine(s.closed)
	l.Space = s.path
	return l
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

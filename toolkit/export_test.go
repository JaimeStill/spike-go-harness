package toolkit

import (
	"os"

	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func (t *Toolkit) Limits(space *os.Root) (sandbox.Limits, error) {
	s, err := t.places.scope(tool.Call{Scratch: space})
	if err != nil {
		return sandbox.Limits{}, err
	}
	return t.limits(s), nil
}

func SetSupported(check func() error) (restore func()) {
	before := supported
	supported = check
	return func() { supported = before }
}

func (t *Toolkit) Fixed() ([]string, error) { return t.fixed() }

func SetOpening(hook func(path string)) (restore func()) {
	before := opening
	opening = hook
	return func() { opening = before }
}

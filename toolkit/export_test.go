package toolkit

import (
	"os"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func (t *Toolkit) Limits(space *os.Root) (sandbox.Limits, error) { return t.limits(space) }

func (t *Toolkit) Fixed() ([]string, error) { return t.fixed() }

func SetOpening(hook func(path string)) (restore func()) {
	before := opening
	opening = hook
	return func() { opening = before }
}

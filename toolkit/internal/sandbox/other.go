//go:build !linux || !(amd64 || arm64)

package sandbox

import "runtime"

// Host returns what this machine offers.
func Host() Kernel { return Kernel{OS: runtime.GOOS, Arch: runtime.GOARCH} }

// Check returns why this machine can't hold a command to its limits, or nil when it can.
func Check() error { return Host().Check() }

// Fixed returns no directory, since no command runs here.
func (l Limits) Fixed() ([]string, error) { return nil, nil }

// Start fails with Check's reason.
func (c Command) Start() (*Run, error) { return nil, Check() }

// Attach fails with Check's reason.
func Attach(string) (*Run, error) { return nil, Check() }

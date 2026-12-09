//go:build linux && (amd64 || arm64)

package sandbox

func SetCloned(hook func(pidfd int)) (restore func()) {
	before := cloned
	cloned = hook
	return func() { cloned = before }
}

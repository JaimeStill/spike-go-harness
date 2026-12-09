package sandbox_test

import (
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func TestAKernelThatCantHoldACommandSaysWhy(t *testing.T) {
	able := sandbox.Kernel{OS: "linux", Arch: "amd64", Landlock: 6, Filter: true, Children: true}
	if err := able.Check(); err != nil {
		t.Errorf("the oldest kernel that works is refused: %v", err)
	}
	arm := able
	arm.Arch = "arm64"
	if err := arm.Check(); err != nil {
		t.Errorf("arm64 is refused: %v", err)
	}
	for want, change := range map[string]func(*sandbox.Kernel){
		"this is darwin":         func(k *sandbox.Kernel) { k.OS = "darwin" },
		"this is riscv64":        func(k *sandbox.Kernel) { k.Arch = "riscv64" },
		"lsm=":                   func(k *sandbox.Kernel) { k.Landlock, k.Disabled = 0, true },
		"no Landlock":            func(k *sandbox.Kernel) { k.Landlock = 0 },
		"version 5":              func(k *sandbox.Kernel) { k.Landlock = 5 },
		"the filter that limits": func(k *sandbox.Kernel) { k.Filter = false },
		"a process's children":   func(k *sandbox.Kernel) { k.Children = false },
	} {
		k := able
		change(&k)
		if err := k.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want it to say %q", k, err, want)
		}
	}
}

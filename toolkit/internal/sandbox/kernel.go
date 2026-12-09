package sandbox

import (
	"errors"
	"fmt"
)

const oldestLandlock = 6

// Kernel is what a machine offers for holding a command to its limits.
type Kernel struct {
	// OS and Arch are named as GOOS and GOARCH name them.
	OS, Arch string
	// Landlock is the version of Landlock's interface, or 0 when the kernel was built without it or
	// something refuses it.
	Landlock int
	// Disabled is whether the kernel has Landlock and didn't enable it as it started.
	Disabled bool
	// Filter is whether a process may filter its own system calls and have another decide one.
	Filter bool
	// Children is whether the kernel lists a process's children in /proc.
	Children bool
}

// Check returns why the kernel can't hold a command to its limits, or nil when it can. It needs Linux on
// amd64 or arm64 with version 6 of Landlock's interface, the first that limits signals, which Linux 6.12
// brought. That version is the kernel's documentation's: only Linux 7.3.6 on amd64 has been tested.
func (k Kernel) Check() error {
	switch {
	case k.OS != "linux":
		return fmt.Errorf("sandbox: only Linux can hold a command to its limits, and this is %s", k.OS)
	case k.Arch != "amd64" && k.Arch != "arm64":
		return fmt.Errorf("sandbox: the system-call filter covers amd64 and arm64, and this is %s", k.Arch)
	case k.Disabled:
		return errors.New("sandbox: this kernel has Landlock but didn't enable it; add landlock to the lsm= list it starts with")
	case k.Landlock == 0:
		return errors.New("sandbox: this kernel has no Landlock, or a container's system-call filter refuses it; it needs Linux 6.12 or later, built with it")
	case k.Landlock < oldestLandlock:
		return fmt.Errorf("sandbox: this kernel's Landlock is version %d, which can't limit signals; version %d, in Linux 6.12, is the oldest that can", k.Landlock, oldestLandlock)
	case !k.Filter:
		return errors.New("sandbox: this kernel, or a container's system-call filter, refuses the filter that limits sockets")
	case !k.Children:
		return errors.New("sandbox: /proc isn't mounted, or this kernel doesn't list a process's children there, so a command's descendants couldn't be stopped")
	}
	return nil
}

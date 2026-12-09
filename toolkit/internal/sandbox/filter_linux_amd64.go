package sandbox

import "golang.org/x/sys/unix"

const (
	nativeArch   = unix.AUDIT_ARCH_X86_64
	foreignCalls = 0x40000000
)

var forkCalls = []uint32{unix.SYS_FORK, unix.SYS_VFORK}

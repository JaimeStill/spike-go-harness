//go:build unix

package toolkit

import "syscall"

const withoutBlocking = syscall.O_NONBLOCK

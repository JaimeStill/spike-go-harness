//go:build linux

package sandbox_test

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

var socketThroughInt80 = []byte{
	0x53,
	0xb8, 0x67, 0x01, 0x00, 0x00,
	0xbb, 0x01, 0x00, 0x00, 0x00,
	0xb9, 0x01, 0x00, 0x00, 0x00,
	0x31, 0xd2,
	0xcd, 0x80,
	0x5b,
	0xc3,
}

var foreignSocket = role("open a Unix socket with a 32-bit call", func(tree) error {
	page, err := unix.Mmap(-1, 0, unix.Getpagesize(), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANONYMOUS)
	if err != nil {
		return err
	}
	copy(page, socketThroughInt80)
	if err := unix.Mprotect(page, unix.PROT_READ|unix.PROT_EXEC); err != nil {
		return err
	}
	entry := unsafe.Pointer(&page[0])
	code := &entry
	result := (*(*func() int32)(unsafe.Pointer(&code)))()
	runtime.KeepAlive(code)
	if result < 0 {
		return unix.Errno(-result)
	}
	return nil
})

func TestA32BitCallCantOpenASocket(t *testing.T) {
	supported(t)
	if out, err := unconfined(t, newTree(t), foreignSocket); err != nil {
		t.Skipf("this kernel takes no 32-bit calls: %v\n%s", err, out)
	}
	escapes(t, foreignSocket, nil)
}

//go:build linux && (amd64 || arm64)

package sandbox

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

const wordSize = 8

type memory struct {
	launch *launch
	mapped []byte
	used   int
}

func newMemory(c Command) (*memory, error) {
	code := filter(c.Limits.Network)
	args := append([]string{c.Path}, c.Args...)
	texts := append([]string{c.Path, c.Dir, "/proc/thread-self/children", "/", supervisorName}, args...)
	texts = append(texts, c.Env...)
	size := int(unsafe.Sizeof(launch{})) + int(unsafe.Sizeof(unix.SockFprog{})) + len(code)*int(unsafe.Sizeof(code[0]))
	size += (len(args) + len(c.Env) + 8) * wordSize
	for _, text := range texts {
		size += len(text) + 1
	}
	page := os.Getpagesize()
	mapped, err := unix.Mmap(-1, 0, (size+page-1)/page*page, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED|unix.MAP_ANONYMOUS)
	if err != nil {
		return nil, fmt.Errorf("making the supervisor's memory: %w", err)
	}
	m := &memory{mapped: mapped}
	l := (*launch)(m.take(int(unsafe.Sizeof(launch{}))))
	program := (*unix.SockFprog)(m.take(int(unsafe.Sizeof(unix.SockFprog{}))))
	instructions := unsafe.Slice((*unix.SockFilter)(m.take(len(code)*int(unsafe.Sizeof(code[0])))), len(code))
	copy(instructions, code)
	program.Len, program.Filter = uint16(len(code)), &instructions[0]
	l.program = uintptr(unsafe.Pointer(program))
	l.args, l.env = m.vector(args), m.vector(c.Env)
	if c.Path != "" {
		l.path = m.text(c.Path)
	}
	l.directory, l.children = m.text(c.Dir), m.text("/proc/thread-self/children")
	l.top, l.name = m.text("/"), m.text(supervisorName)
	l.listener = ^uintptr(0)
	l.watched[0] = 1<<(unix.SIGCHLD-1) | 1<<(unix.SIGTERM-1)
	l.pause = unix.Timespec{Nsec: 1e6}
	m.launch = l
	return m, nil
}

func (m *memory) take(size int) unsafe.Pointer {
	at := unsafe.Pointer(&m.mapped[m.used])
	m.used += (size + wordSize - 1) / wordSize * wordSize
	return at
}

func (m *memory) text(s string) uintptr {
	at := &m.mapped[m.used]
	m.used += copy(m.mapped[m.used:], s) + 1
	return uintptr(unsafe.Pointer(at))
}

func (m *memory) vector(all []string) uintptr {
	entries := unsafe.Slice((*uintptr)(m.take((len(all)+1)*wordSize)), len(all)+1)
	m.texts(all, entries)
	return uintptr(unsafe.Pointer(&entries[0]))
}

func (m *memory) texts(all []string, entries []uintptr) {
	for i, s := range all {
		entries[i] = m.text(s)
	}
	m.used = (m.used + wordSize - 1) / wordSize * wordSize
}

func (m *memory) release() { _ = unix.Munmap(m.mapped) }

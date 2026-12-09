//go:build linux && (amd64 || arm64)

package sandbox

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	recorded  = 1 << 63
	refused   = 1 << 62
	abandoned = 1 << 61
	lastFD    = 1<<32 - 1
	lastUser  = 0x5000 << 32
	firstHeap = 4 << 30
	heapSpan  = 1 << 40
	stackRoom = 64 << 10
)

const (
	stepSupervise = 1 + iota
	stepClone
	stepDirectory
	stepPrivileges
	stepRules
	stepFilter
	stepDescriptors
	stepRun
)

type record struct {
	version    uint64
	supervisor uint64
	started    uint64
	exited     uint64
	complete   uint64
	until      uint64
}

type launch struct {
	record *record

	path, args, env, directory uintptr
	children, top, name        uintptr
	program                    uintptr
	null, output, rules, ready uintptr
	state                      uintptr
	keep                       [5]uintptr
	arguments, argumentsEnd    uintptr

	pidfd    int32
	command  uintptr
	listener uintptr
	signals  uintptr
	listed   uintptr
	refusal  uintptr
	stopping uintptr
	killed   uintptr
	alone    uintptr

	watched  [1]uint64
	nothing  [1]uint64
	standard [4]uint64
	pause    unix.Timespec
	now      unix.Timespec
	hosts    unix.Flock_t
	poll     [2]unix.PollFd
	request  [10]uint64
	reply    [3]uint64
	info     [16]uint64
	buffer   [4096]byte
}

//go:norace
//go:nosplit
//go:noinline
func clone(l *launch) (uintptr, syscall.Errno) {
	pid, _, errno := syscall.RawSyscall6(unix.SYS_CLONE, unix.CLONE_PIDFD, 0, uintptr(unsafe.Pointer(&l.pidfd)), 0, 0, 0)
	if errno != 0 || pid != 0 {
		return pid, errno
	}
	_, _, errno = syscall.RawSyscall6(unix.SYS_PRCTL, unix.PR_SET_DUMPABLE, 0, 0, 0, 0, 0)
	note(l, stepSupervise, errno)
	closeInherited(l)
	becomeSupervisor(l)
	if l.refusal == 0 {
		startCommand(l)
	}
	publishStart(l)
	forgetHost(l)
	for {
		collect(l)
		if l.stopping != 0 {
			killChildren(l)
			continue
		}
		awaitEvent(l)
		seekHost(l)
		if l.stopping == 0 && l.poll[1].Revents&unix.POLLIN != 0 {
			permitFork(l)
		}
	}
}

//go:norace
//go:nosplit
//go:noinline
func closeInherited(l *launch) {
	closeBetween(l, 0, l.keep[0])
	closeBetween(l, l.keep[0]+1, l.keep[1])
	closeBetween(l, l.keep[1]+1, l.keep[2])
	closeBetween(l, l.keep[2]+1, l.keep[3])
	closeBetween(l, l.keep[3]+1, l.keep[4])
	closeBetween(l, l.keep[4]+1, lastFD)
	_, _, errno := syscall.RawSyscall6(unix.SYS_DUP3, l.null, 0, 0, 0, 0, 0)
	note(l, stepSupervise, errno)
	_, _, errno = syscall.RawSyscall6(unix.SYS_DUP3, l.null, 1, 0, 0, 0, 0)
	note(l, stepSupervise, errno)
	_, _, errno = syscall.RawSyscall6(unix.SYS_DUP3, l.null, 2, 0, 0, 0, 0)
	note(l, stepSupervise, errno)
}

//go:norace
//go:nosplit
//go:noinline
func closeBetween(l *launch, from, to uintptr) {
	if from < to {
		_, _, errno := syscall.RawSyscall6(unix.SYS_CLOSE_RANGE, from, to-1, 0, 0, 0, 0)
		note(l, stepSupervise, errno)
	}
}

//go:norace
//go:nosplit
//go:noinline
func becomeSupervisor(l *launch) {
	pid, _, _ := syscall.RawSyscall6(unix.SYS_GETPID, 0, 0, 0, 0, 0, 0)
	l.record.supervisor = uint64(pid)
	_, _, _ = syscall.RawSyscall6(unix.SYS_SETSID, 0, 0, 0, 0, 0, 0)
	_, _, _ = syscall.RawSyscall6(unix.SYS_PRCTL, unix.PR_SET_NAME, l.name, 0, 0, 0, 0)
	_, _, errno := syscall.RawSyscall6(unix.SYS_PRCTL, unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0, 0)
	note(l, stepSupervise, errno)
	l.signals, _, errno = syscall.RawSyscall6(unix.SYS_SIGNALFD4, ^uintptr(0), uintptr(unsafe.Pointer(&l.watched)), 8, unix.SFD_CLOEXEC|unix.SFD_NONBLOCK, 0, 0)
	note(l, stepSupervise, errno)
	l.listed, _, errno = syscall.RawSyscall6(unix.SYS_OPENAT, 0, l.children, unix.O_RDONLY|unix.O_CLOEXEC, 0, 0, 0)
	note(l, stepSupervise, errno)
}

//go:norace
//go:nosplit
//go:noinline
func note(l *launch, step uintptr, errno syscall.Errno) {
	if errno != 0 && l.refusal == 0 {
		l.refusal = step<<32 | uintptr(errno)
	}
}

//go:norace
//go:nosplit
//go:noinline
func startCommand(l *launch) {
	pid, _, errno := syscall.RawSyscall6(unix.SYS_CLONE, unix.CLONE_VFORK|unix.CLONE_FILES|uintptr(unix.SIGCHLD), 0, 0, 0, 0, 0)
	if errno == 0 && pid == 0 {
		leaveHost(l)
		if l.refusal == 0 {
			confine(l)
		}
		if l.refusal == 0 {
			connect(l)
		}
		if l.refusal == 0 && l.path != 0 {
			execute(l)
		}
		for {
			_, _, _ = syscall.RawSyscall6(unix.SYS_EXIT_GROUP, 0, 0, 0, 0, 0, 0)
		}
	}
	note(l, stepClone, errno)
	l.command = pid
}

//go:norace
//go:nosplit
//go:noinline
func leaveHost(l *launch) {
	_, _, _ = syscall.RawSyscall6(unix.SYS_SETSID, 0, 0, 0, 0, 0, 0)
	for signal := uintptr(1); signal <= 64; signal++ {
		_, _, _ = syscall.RawSyscall6(unix.SYS_RT_SIGACTION, signal, uintptr(unsafe.Pointer(&l.standard)), 0, 8, 0, 0)
	}
	_, _, errno := syscall.RawSyscall6(unix.SYS_CHDIR, l.directory, 0, 0, 0, 0, 0)
	note(l, stepDirectory, errno)
}

//go:norace
//go:nosplit
//go:noinline
func confine(l *launch) {
	_, _, errno := syscall.RawSyscall6(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0)
	note(l, stepPrivileges, errno)
	_, _, errno = syscall.RawSyscall6(unix.SYS_LANDLOCK_RESTRICT_SELF, l.rules, 0, 0, 0, 0, 0)
	note(l, stepRules, errno)
	listener, _, errno := syscall.RawSyscall6(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER,
		unix.SECCOMP_FILTER_FLAG_NEW_LISTENER|unix.SECCOMP_FILTER_FLAG_WAIT_KILLABLE_RECV, l.program, 0, 0, 0)
	note(l, stepFilter, errno)
	if errno == 0 {
		l.listener = listener
	}
}

//go:norace
//go:nosplit
//go:noinline
func connect(l *launch) {
	_, _, errno := syscall.RawSyscall6(unix.SYS_CLOSE_RANGE, 3, lastFD, unix.CLOSE_RANGE_UNSHARE|unix.CLOSE_RANGE_CLOEXEC, 0, 0, 0)
	note(l, stepDescriptors, errno)
	if errno != 0 || l.path == 0 {
		return
	}
	_, _, errno = syscall.RawSyscall6(unix.SYS_DUP3, l.output, 1, 0, 0, 0, 0)
	note(l, stepDescriptors, errno)
	_, _, errno = syscall.RawSyscall6(unix.SYS_DUP3, l.output, 2, 0, 0, 0, 0)
	note(l, stepDescriptors, errno)
}

//go:norace
//go:nosplit
//go:noinline
func execute(l *launch) {
	_, _, _ = syscall.RawSyscall6(unix.SYS_RT_SIGPROCMASK, unix.SIG_SETMASK, uintptr(unsafe.Pointer(&l.nothing)), 0, 8, 0, 0)
	_, _, errno := syscall.RawSyscall6(unix.SYS_EXECVE, l.path, l.args, l.env, 0, 0, 0)
	note(l, stepRun, errno)
}

//go:norace
//go:nosplit
//go:noinline
func forgetHost(l *launch) {
	_, _, _ = syscall.RawSyscall6(unix.SYS_CLOSE, l.null, 0, 0, 0, 0, 0)
	_, _, _ = syscall.RawSyscall6(unix.SYS_CLOSE, l.output, 0, 0, 0, 0, 0)
	_, _, _ = syscall.RawSyscall6(unix.SYS_CLOSE, l.rules, 0, 0, 0, 0, 0)
	_, _, _ = syscall.RawSyscall6(unix.SYS_CHDIR, l.top, 0, 0, 0, 0, 0)
	_, _, _ = syscall.RawSyscall6(unix.SYS_MADVISE, l.arguments, l.argumentsEnd-l.arguments, unix.MADV_DONTNEED, 0, 0, 0)
	var local uintptr
	here := uintptr(unsafe.Pointer(&local)) &^ (stackRoom - 1)
	if uintptr(unsafe.Pointer(l)) < lastUser || here < firstHeap+stackRoom || here > lastUser-2*stackRoom {
		return
	}
	from := uintptr(firstHeap)
	if here > firstHeap+heapSpan {
		from = here - heapSpan
	}
	to := min(here+heapSpan, lastUser)
	_, _, _ = syscall.RawSyscall6(unix.SYS_MADVISE, from, here-stackRoom-from, unix.MADV_DONTNEED, 0, 0, 0)
	_, _, _ = syscall.RawSyscall6(unix.SYS_MADVISE, here+2*stackRoom, to-here-2*stackRoom, unix.MADV_DONTNEED, 0, 0, 0)
}

//go:norace
//go:nosplit
//go:noinline
func publishStart(l *launch) {
	if l.refusal == 0 {
		l.record.started = recorded | uint64(l.command)
	} else {
		l.record.started = refused | uint64(l.refusal)
		l.command = 0
	}
	_, _, _ = syscall.RawSyscall6(unix.SYS_CLOSE, l.ready, 0, 0, 0, 0, 0)
}

//go:norace
//go:nosplit
//go:noinline
func collect(l *launch) {
	options := uintptr(unix.WEXITED | unix.WNOWAIT | unix.WALL | unix.WNOHANG)
	if l.killed != 0 {
		options &^= unix.WNOHANG
	}
	for {
		l.info[2] = 0
		_, _, errno := syscall.RawSyscall6(unix.SYS_WAITID, unix.P_ALL, 0, uintptr(unsafe.Pointer(&l.info)), options, 0, 0)
		if errno == unix.ECHILD {
			l.record.complete = recorded | uint64(l.alone)
			_, _, _ = syscall.RawSyscall6(unix.SYS_EXIT_GROUP, 0, 0, 0, 0, 0, 0)
		}
		pid := uintptr(uint32(l.info[2]))
		if errno != 0 || pid == 0 {
			return
		}
		if pid == l.command {
			l.record.exited = recorded | uint64(l.alone) | uint64(uint32(l.info[1]))<<32 | uint64(uint32(l.info[3]))
		}
		_, _, _ = syscall.RawSyscall6(unix.SYS_WAIT4, pid, 0, unix.WALL, 0, 0, 0)
		options |= unix.WNOHANG
	}
}

//go:norace
//go:nosplit
//go:noinline
func awaitEvent(l *launch) {
	l.poll[0].Fd, l.poll[0].Events, l.poll[0].Revents = int32(l.signals), unix.POLLIN, 0
	l.poll[1].Fd, l.poll[1].Events, l.poll[1].Revents = int32(l.listener), unix.POLLIN, 0
	l.pause.Sec, l.pause.Nsec = 1, 0
	_, _, _ = syscall.RawSyscall6(unix.SYS_PPOLL, uintptr(unsafe.Pointer(&l.poll)), 2, uintptr(unsafe.Pointer(&l.pause)), 0, 0, 0)
	if l.poll[1].Revents != 0 && l.poll[1].Revents&unix.POLLIN == 0 {
		closeListener(l)
	}
	if l.poll[0].Revents == 0 {
		return
	}
	size, _, errno := syscall.RawSyscall6(unix.SYS_READ, l.signals, uintptr(unsafe.Pointer(&l.buffer)), unsafe.Sizeof(unix.SignalfdSiginfo{}), 0, 0, 0)
	if errno == 0 && size != 0 && l.buffer[0] == byte(unix.SIGTERM) {
		l.stopping = 1
		closeListener(l)
	}
}

//go:norace
//go:nosplit
//go:noinline
func seekHost(l *launch) {
	l.hosts.Type, l.hosts.Whence, l.hosts.Start, l.hosts.Len, l.hosts.Pid = unix.F_WRLCK, unix.SEEK_SET, hostLock, 1, 0
	_, _, errno := syscall.RawSyscall6(unix.SYS_FCNTL, l.state, unix.F_OFD_GETLK, uintptr(unsafe.Pointer(&l.hosts)), 0, 0, 0)
	if errno != 0 || l.hosts.Type != unix.F_UNLCK || l.stopping != 0 {
		return
	}
	_, _, errno = syscall.RawSyscall6(unix.SYS_CLOCK_GETTIME, unix.CLOCK_MONOTONIC, uintptr(unsafe.Pointer(&l.now)), 0, 0, 0, 0)
	if errno != 0 || uint64(l.now.Sec)*1e9+uint64(l.now.Nsec) < l.record.until {
		return
	}
	collect(l)
	l.alone, l.stopping = abandoned, 1
	closeListener(l)
}

//go:norace
//go:nosplit
//go:noinline
func closeListener(l *launch) {
	if int32(l.listener) >= 0 {
		_, _, _ = syscall.RawSyscall6(unix.SYS_CLOSE, l.listener, 0, 0, 0, 0, 0)
		l.listener = ^uintptr(0)
	}
}

//go:norace
//go:nosplit
//go:noinline
func permitFork(l *launch) {
	l.request[0], l.request[1], l.request[2], l.request[3], l.request[4] = 0, 0, 0, 0, 0
	l.request[5], l.request[6], l.request[7], l.request[8], l.request[9] = 0, 0, 0, 0, 0
	_, _, errno := syscall.RawSyscall6(unix.SYS_IOCTL, l.listener, unix.SECCOMP_IOCTL_NOTIF_RECV, uintptr(unsafe.Pointer(&l.request)), 0, 0, 0)
	if errno != 0 {
		return
	}
	l.reply[0], l.reply[1], l.reply[2] = l.request[0], 0, unix.SECCOMP_USER_NOTIF_FLAG_CONTINUE<<32
	_, _, _ = syscall.RawSyscall6(unix.SYS_IOCTL, l.listener, unix.SECCOMP_IOCTL_NOTIF_SEND, uintptr(unsafe.Pointer(&l.reply)), 0, 0, 0)
}

//go:norace
//go:nosplit
//go:noinline
func killChildren(l *launch) {
	l.killed = 0
	pid, offset := uintptr(0), uintptr(0)
	for {
		size, _, errno := syscall.RawSyscall6(unix.SYS_PREAD64, l.listed, uintptr(unsafe.Pointer(&l.buffer)), 4096, offset, 0, 0)
		if errno != 0 || size == 0 {
			break
		}
		offset += size
		for at := unsafe.Pointer(&l.buffer); size > 0; size-- {
			digit := *(*byte)(at)
			at = unsafe.Add(at, 1)
			if digit >= '0' && digit <= '9' {
				pid = pid*10 + uintptr(digit-'0')
				continue
			}
			if pid > 1 {
				_, _, _ = syscall.RawSyscall6(unix.SYS_KILL, pid, uintptr(unix.SIGKILL), 0, 0, 0, 0)
				l.killed++
			}
			pid = 0
		}
	}
	if l.killed == 0 {
		l.pause.Sec, l.pause.Nsec = 0, 1e6
		_, _, _ = syscall.RawSyscall6(unix.SYS_PPOLL, 0, 0, uintptr(unsafe.Pointer(&l.pause)), 0, 0, 0)
	}
}

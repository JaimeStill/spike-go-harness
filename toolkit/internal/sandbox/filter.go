//go:build linux && (amd64 || arm64)

package sandbox

import "golang.org/x/sys/unix"

const (
	callNumber    = 0
	callArch      = 4
	callArguments = 16
	socketKind    = 0xf

	permit  = unix.SECCOMP_RET_ALLOW
	refuse  = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
	unknown = unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)
	ask     = unix.SECCOMP_RET_USER_NOTIF
)

var refusedCalls = []uint32{
	unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER,
	unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY,
	unix.SYS_SHMGET, unix.SYS_SHMAT, unix.SYS_SHMCTL,
	unix.SYS_SEMGET, unix.SYS_SEMOP, unix.SYS_SEMTIMEDOP, unix.SYS_SEMCTL,
	unix.SYS_MSGGET, unix.SYS_MSGSND, unix.SYS_MSGRCV, unix.SYS_MSGCTL,
	unix.SYS_MQ_OPEN, unix.SYS_MQ_UNLINK,
}

func load(offset uint32) unix.SockFilter {
	return unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: offset}
}

func argument(n uint32) unix.SockFilter { return load(callArguments + 8*n) }

func answer(action uint32) unix.SockFilter {
	return unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: action}
}

func skip(test uint16, value uint32, whenTrue, whenFalse uint8) unix.SockFilter {
	return unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_K | test, K: value, Jt: whenTrue, Jf: whenFalse}
}

func filter(network bool) []unix.SockFilter {
	code := []unix.SockFilter{
		load(callArch), skip(unix.BPF_JEQ, nativeArch, 1, 0), answer(unknown),
		load(callNumber), skip(unix.BPF_JGE, foreignCalls, 0, 1), answer(unknown),
	}
	on := func(call uint32, body ...unix.SockFilter) {
		code = append(code, skip(unix.BPF_JEQ, call, 0, uint8(len(body))))
		code = append(code, body...)
	}
	if network {
		on(unix.SYS_SOCKET,
			argument(0),
			skip(unix.BPF_JEQ, unix.AF_INET, 5, 0),
			skip(unix.BPF_JEQ, unix.AF_INET6, 4, 0),
			skip(unix.BPF_JEQ, unix.AF_NETLINK, 0, 2),
			argument(2),
			skip(unix.BPF_JEQ, unix.NETLINK_ROUTE, 1, 0),
			answer(refuse), answer(permit))
	} else {
		on(unix.SYS_SOCKET, answer(refuse))
	}
	on(unix.SYS_SOCKETPAIR,
		argument(1),
		unix.SockFilter{Code: unix.BPF_ALU | unix.BPF_AND | unix.BPF_K, K: socketKind},
		skip(unix.BPF_JEQ, unix.SOCK_STREAM, 2, 0),
		skip(unix.BPF_JEQ, unix.SOCK_SEQPACKET, 1, 0),
		answer(refuse), answer(permit))
	on(unix.SYS_PRLIMIT64, argument(0), skip(unix.BPF_JEQ, 0, 1, 0), answer(refuse), answer(permit))
	for _, call := range refusedCalls {
		on(call, answer(refuse))
	}
	on(unix.SYS_CLONE3, answer(unknown))
	on(unix.SYS_CLONE, argument(0), skip(unix.BPF_JSET, unix.CLONE_THREAD, 0, 1), answer(permit), answer(ask))
	for _, call := range forkCalls {
		on(call, answer(ask))
	}
	return append(code, answer(permit))
}

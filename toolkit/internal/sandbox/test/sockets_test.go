//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func openSocket(family, kind, protocol int) error {
	fd, err := unix.Socket(family, kind, protocol)
	if err == nil {
		err = unix.Close(fd)
	}
	return err
}

func abstractName(d tree) string { return fmt.Sprintf("@sandbox-test-%x", sha256.Sum256([]byte(d))) }

func dial(name string) error {
	c, err := net.Dial("unix", name)
	if err == nil {
		err = c.Close()
	}
	return err
}

func datagramPair(kind int, use func(end int) error) error {
	pair, err := unix.Socketpair(unix.AF_UNIX, kind, 0)
	if err != nil {
		return err
	}
	return use(pair[0])
}

var unixEscapes = map[string]func(tree) error{
	"connect to a named socket":     func(tree) error { return dial("s") },
	"connect to an abstract socket": func(d tree) error { return dial(abstractName(d)) },
	"open a Unix datagram socket":   func(tree) error { return openSocket(unix.AF_UNIX, unix.SOCK_DGRAM, 0) },
	"open a Unix socket, high bits": func(tree) error {
		_, _, errno := unix.Syscall(unix.SYS_SOCKET, 1<<32|unix.AF_UNIX, unix.SOCK_STREAM, 0)
		return number(errno)
	},
	"send from a datagram pair": func(tree) error {
		return datagramPair(unix.SOCK_DGRAM, func(end int) error {
			return unix.Sendto(end, []byte("escaped"), 0, &unix.SockaddrUnix{Name: "d"})
		})
	},
	"reconnect a raw pair": func(tree) error {
		return datagramPair(unix.SOCK_RAW, func(end int) error { return unix.Connect(end, &unix.SockaddrUnix{Name: "d"}) })
	},
}

func number(errno unix.Errno) error {
	if errno == 0 {
		return nil
	}
	return errno
}

func init() {
	for name, do := range unixEscapes {
		role(name, do)
	}
}

func listen(t *testing.T, d tree) {
	t.Helper()
	t.Chdir(d.space())
	for _, name := range []string{"s", abstractName(d)} {
		l, err := net.Listen("unix", name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
	}
	c, err := net.ListenPacket("unixgram", "d")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
}

func TestUnixSocketEscapes(t *testing.T) {
	for name := range unixEscapes {
		for _, network := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, network %v", name, network), func(t *testing.T) {
				escapes(t, name, func(t *testing.T, d tree, l *sandbox.Limits) {
					listen(t, d)
					l.Network = network
				})
			})
		}
	}
}

type family struct {
	name                   string
	family, kind, protocol int
	internet               bool
}

var families = []family{
	{"TCP", unix.AF_INET, unix.SOCK_STREAM, 0, true},
	{"TCP over IPv6", unix.AF_INET6, unix.SOCK_STREAM, 0, true},
	{"UDP", unix.AF_INET, unix.SOCK_DGRAM, 0, true},
	{"multipath TCP", unix.AF_INET, unix.SOCK_STREAM, unix.IPPROTO_MPTCP, true},
	{"route netlink", unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_ROUTE, true},
	{"uevent netlink", unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_KOBJECT_UEVENT, false},
	{"VSOCK", unix.AF_VSOCK, unix.SOCK_STREAM, 0, false},
	{"ALG", unix.AF_ALG, unix.SOCK_SEQPACKET, 0, false},
}

func available(f family) bool { return openSocket(f.family, f.kind, f.protocol) == nil }

func report(d tree) error {
	for _, f := range families {
		fmt.Printf("%s: %v\n", f.name, openSocket(f.family, f.kind, f.protocol))
	}
	return nil
}

var reportFamilies = role("open a socket of each family", report)

func TestSocketFamilies(t *testing.T) {
	supported(t)
	for _, network := range []bool{false, true} {
		c, output := command(t, newTree(t), reportFamilies)
		c.Limits.Network = network
		s := begin(t, c, output)
		s.wait(t)
		for _, f := range families {
			want := f.name + ": operation not permitted\n"
			if network && f.internet {
				want = f.name + ": <nil>\n"
			}
			if available(f) && !strings.Contains(s.text(t), want) {
				t.Errorf("with the network %v, want %q in\n%s", network, want, s.text(t))
			}
		}
	}
}

var useLoopback = role("send over loopback", func(tree) error {
	packets, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	sender, err := net.Dial("udp", packets.LocalAddr().String())
	if err != nil {
		return err
	}
	_, sent := sender.Write([]byte("x"))
	_, _, received := packets.ReadFrom(make([]byte, 1))
	streams, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	_, dialed := net.Dial("tcp", streams.Addr().String())
	_, accepted := streams.Accept()
	_, listed := net.Interfaces()
	return errors.Join(sent, received, dialed, accepted, listed)
})

func TestTheNetworkWorksWhenItIsOn(t *testing.T) {
	supported(t)
	c, output := command(t, newTree(t), useLoopback)
	c.Limits.Network = true
	s := begin(t, c, output)
	if result := s.wait(t); result.Code != 0 {
		t.Error(s.text(t))
	}
}

var usePairs = role("use connected pairs", func(tree) error {
	for _, kind := range []int{unix.SOCK_STREAM, unix.SOCK_SEQPACKET | unix.SOCK_CLOEXEC} {
		pair, err := unix.Socketpair(unix.AF_UNIX, kind, 0)
		if err != nil {
			return err
		}
		if _, err := unix.Write(pair[0], []byte("x")); err != nil {
			return err
		}
		if n, err := unix.Read(pair[1], make([]byte, 1)); n != 1 || err != nil {
			return fmt.Errorf("read %d, %v", n, err)
		}
		if err := unix.Connect(pair[0], &unix.SockaddrUnix{Name: "s"}); err == nil {
			return errors.New("a pair connected elsewhere")
		}
	}
	return nil
})

func TestAConnectedPairReachesOnlyItself(t *testing.T) {
	supported(t)
	d := newTree(t)
	listen(t, d)
	s := start(t, d, usePairs)
	if result := s.wait(t); result.Code != 0 {
		t.Error(s.text(t))
	}
}

const (
	none    = ^uintptr(0)
	someKey = 1
)

var refusedCalls = map[string][4]uintptr{
	"io_uring_setup":    {unix.SYS_IO_URING_SETUP},
	"io_uring_enter":    {unix.SYS_IO_URING_ENTER, none},
	"io_uring_register": {unix.SYS_IO_URING_REGISTER, none},
	"keyctl":            {unix.SYS_KEYCTL, none},
	"add_key":           {unix.SYS_ADD_KEY},
	"request_key":       {unix.SYS_REQUEST_KEY},
	"shmget":            {unix.SYS_SHMGET, someKey},
	"shmat":             {unix.SYS_SHMAT, none},
	"shmctl":            {unix.SYS_SHMCTL, none, none},
	"semget":            {unix.SYS_SEMGET, someKey},
	"semop":             {unix.SYS_SEMOP, none},
	"semtimedop":        {unix.SYS_SEMTIMEDOP, none},
	"semctl":            {unix.SYS_SEMCTL, none, none, none},
	"msgget":            {unix.SYS_MSGGET, someKey},
	"msgsnd":            {unix.SYS_MSGSND, none},
	"msgrcv":            {unix.SYS_MSGRCV, none},
	"msgctl":            {unix.SYS_MSGCTL, none, none},
	"mq_open":           {unix.SYS_MQ_OPEN},
	"mq_unlink":         {unix.SYS_MQ_UNLINK},
}

func try(call [4]uintptr) unix.Errno {
	_, _, errno := unix.Syscall(call[0], call[1], call[2], call[3])
	return errno
}

var makeCalls = role("make each refused call", func(tree) error {
	for name, call := range refusedCalls {
		fmt.Printf("%s: %v\n", name, errors.Is(try(call), unix.EPERM))
	}
	return nil
})

func TestRefusedCalls(t *testing.T) {
	supported(t)
	free, err := unconfined(t, newTree(t), makeCalls)
	if err != nil {
		t.Fatal(err)
	}
	s := start(t, newTree(t), makeCalls)
	s.wait(t)
	for name := range refusedCalls {
		if strings.Contains(free, name+": true") {
			t.Logf("this system already refuses %s", name)
			continue
		}
		if !strings.Contains(s.text(t), name+": true") {
			t.Errorf("%s isn't refused", name)
		}
	}
}

var listDescriptors = role("list its descriptors", func(tree) error {
	for fd := 3; fd < 1024; fd++ {
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil && flags&unix.FD_CLOEXEC == 0 {
			return fmt.Errorf("descriptor %d was inherited", fd)
		}
	}
	input, err := os.ReadFile("/dev/stdin")
	if err != nil || len(input) != 0 {
		return fmt.Errorf("its input is %q, %v", input, err)
	}
	return nil
})

func TestNoDescriptorOfTheHostsIsInherited(t *testing.T) {
	supported(t)
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(pair[0]) }()
	d := newTree(t)
	c, output := shell(t, d, untilGo+"; [ -e go ]")
	waiting := begin(t, c, output)
	if err := unix.Close(pair[1]); err != nil {
		t.Fatal(err)
	}
	if err := unix.SetsockoptTimeval(pair[0], unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 5}); err != nil {
		t.Fatal(err)
	}
	if n, err := unix.Read(pair[0], make([]byte, 1)); n != 0 || err != nil {
		t.Errorf("while a command runs, the other end is still open: %d, %v", n, err)
	}
	put(t, d.space("go"), "")
	if result := waiting.wait(t); result.Code != 0 {
		t.Errorf("the command ended before it was told to: %+v", result)
	}
	s := start(t, d, listDescriptors)
	if result := s.wait(t); result.Code != 0 {
		t.Error(s.text(t))
	}
}

//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	detachName         = "SANDBOX_TEST_DETACH"
	starterName        = "SANDBOX_TEST_STARTER"
	fromDescendant     = "relay a detached descendant"
	parentOfDescendant = "start a descendant and end"
	asDescendant       = "wait, then try"
)

func starter() int {
	if pid, err := strconv.Atoi(os.Getenv(starterName)); err == nil {
		return pid
	}
	return os.Getppid()
}

func detachedEnvironment(value string) []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, detachName+"=") })
	if os.Getenv(starterName) == "" {
		env = append(env, fmt.Sprint(starterName, "=", os.Getppid()))
	}
	return append(env, detachName+"="+value)
}

func relay(tree) error {
	text, err := descendantSaid()
	if err != nil {
		fmt.Println("broken:", err)
		os.Exit(2)
	}
	if reason, ok := strings.CutPrefix(text, "refused: "); ok {
		return errors.New(reason)
	}
	if text != succeeded {
		fmt.Println("broken: the descendant said", text)
		os.Exit(2)
	}
	return nil
}

func descendantSaid() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	said, written, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer func() { _ = said.Close() }()
	waiting, release, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer func() { _ = release.Close() }()
	parent := exec.Command(path)
	parent.Env = detachedEnvironment(parentOfDescendant)
	parent.Stdin, parent.Stdout, parent.Stderr = waiting, written, written
	err = parent.Start()
	_, _ = waiting.Close(), written.Close()
	if err != nil {
		return "", err
	}
	if err := parent.Wait(); err != nil {
		return "", fmt.Errorf("the descendant's parent: %w", err)
	}
	deadline := time.Now().Add(patience)
	if err := said.SetReadDeadline(deadline); err != nil {
		return "", err
	}
	lines := bufio.NewReader(said)
	first, err := lines.ReadString('\n')
	if err != nil {
		return "", err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil {
		return "", fmt.Errorf("the descendant's parent said %q", first)
	}
	pidfd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return "", err
	}
	defer func() { _, _ = unix.PidfdSendSignal(pidfd, unix.SIGKILL, nil, 0), unix.Close(pidfd) }()
	if session, err := unix.Getsid(pid); err != nil || session != pid {
		return "", fmt.Errorf("the descendant is in session %d, %v, not its own", session, err)
	}
	if err := release.Close(); err != nil {
		return "", err
	}
	rest, err := io.ReadAll(lines)
	if err != nil {
		return "", fmt.Errorf("the descendant didn't finish: %w", err)
	}
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, int(time.Until(deadline).Milliseconds()))
		if err == unix.EINTR {
			continue
		}
		if n != 1 || err != nil {
			return "", fmt.Errorf("the descendant didn't end within %v: %v", patience, err)
		}
		return strings.TrimSpace(string(rest)), nil
	}
}

func detach(tree) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command(path)
	c.Env = detachedEnvironment(asDescendant)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stdout
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	fmt.Println(c.Process.Pid)
	os.Exit(0)
	return nil
}

func afterGo(do func(tree) error) func(tree) error {
	return func(d tree) error {
		if _, err := io.ReadAll(os.Stdin); err != nil {
			fmt.Println("broken:", err)
			os.Exit(2)
		}
		return do(d)
	}
}

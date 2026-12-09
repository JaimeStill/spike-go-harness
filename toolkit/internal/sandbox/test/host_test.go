//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const goneBound = 10 * time.Second

func startNamed(d tree, name, then string, grace time.Duration) (*sandbox.Run, error) {
	output, err := os.Create(d.at("records", name+".output"))
	if err != nil {
		return nil, err
	}
	return sandbox.Command{
		Limits: d.limits(), Path: "/bin/sh", Env: []string{"PATH=/usr/bin:/bin"}, Dir: d.space(), Output: output,
		Args:  []string{"-c", "setsid sleep 300 & echo $! >" + name + ".child; echo $$ >" + name + ".pid; " + then},
		State: d.at("records", name), Grace: grace,
	}.Start()
}

var leavesMuch = role("be a host that leaves two runs and a child", func(d tree) error {
	if _, err := startNamed(d, "first", "while :; do /bin/true; done", 0); err != nil {
		return err
	}
	if _, err := sandbox.Attach(d.at("records/first")); err != nil {
		return err
	}
	child := exec.Command("/bin/sleep", "300")
	if err := child.Start(); err != nil {
		return err
	}
	if err := os.WriteFile(d.space("other.pid"), []byte(fmt.Sprintln(child.Process.Pid)), 0o600); err != nil {
		return err
	}
	if _, err := startNamed(d, "second", "wait", time.Hour); err != nil {
		return err
	}
	for _, name := range []string{"first.pid", "first.child", "second.pid", "second.child"} {
		for deadline := time.Now().Add(patience); pidIn(d.space(name)) == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				return fmt.Errorf("%s not written within %v", name, patience)
			}
		}
	}
	fmt.Println("started")
	time.Sleep(time.Minute)
	return nil
})

func killHost(t *testing.T, d tree, name string) {
	t.Helper()
	c := exec.CommandContext(t.Context(), self(t))
	c.Env = environment(d, name)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	said := make([]byte, len("started"))
	_, _ = out.Read(said)
	if err := c.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	if string(said) != "started" {
		t.Fatalf("the host said %q", said)
	}
}

func TestARunEndsOnceNoHostIsLeft(t *testing.T) {
	supported(t)
	d := newTree(t)
	killHost(t, d, leavesMuch)
	killed := time.Now()
	t.Cleanup(func() {
		for _, name := range []string{"first", "second"} {
			if run, err := sandbox.Attach(d.at("records", name)); err == nil {
				_, _ = run.Leave(context.Background(), func() {})
			}
		}
	})
	held := map[string]int{}
	for _, name := range []string{"first.pid", "first.child", "second.pid", "second.child", "other.pid"} {
		eventually(t, name+" is written", func() bool { return pidIn(d.space(name)) != 0 })
		if fd, err := unix.PidfdOpen(pidIn(d.space(name)), 0); err == nil {
			held[name] = fd
			defer func() { _ = unix.Close(fd) }()
		}
	}
	defer func() { _ = unix.PidfdSendSignal(held["other.pid"], unix.SIGKILL, nil, 0) }()
	for _, name := range []string{"first.pid", "first.child"} {
		if fd, ok := held[name]; ok {
			eventually(t, name+" ended", func() bool { return !alive(fd) })
		}
	}
	if took := time.Since(killed); took > goneBound {
		t.Errorf("the run ended %v after its host", took)
	}
	for _, name := range []string{"second.pid", "second.child", "other.pid"} {
		if fd, ok := held[name]; !ok || !alive(fd) {
			t.Errorf("%s ended, though its grace hasn't passed or it isn't a run's", name)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	first, err := sandbox.Attach(d.at("records/first"))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-first.Done():
	case <-ctx.Done():
		t.Fatal("the run isn't over")
	}
	got, err := first.Wait(ctx)
	if err != nil || !got.Unattended || !first.Unattended() {
		t.Errorf("Wait() = %+v, %v, and the run was ended unattended: %v, want both unattended", got, err, first.Unattended())
	}
	second, err := sandbox.Attach(d.at("records/second"))
	if err != nil {
		t.Fatal(err)
	}
	if last, err := second.Leave(ctx, func() {}); !last || err != nil {
		t.Errorf("Leave() = %v, %v", last, err)
	}
	if got, err := second.Wait(ctx); err != nil || got.Unattended || second.Unattended() {
		t.Errorf("stopped by its host, it ended with %+v, %v", got, err)
	}
}

func TestAHostThatAttachesKeepsARun(t *testing.T) {
	supported(t)
	d := newTree(t)
	run, err := startNamed(d, "run", "wait", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	other, err := sandbox.Attach(d.at("records/run"))
	if err != nil {
		t.Fatal(err)
	}
	if last, err := run.Leave(ctx, func() { t.Error("the first to leave was the last") }); last || err != nil {
		t.Errorf("Leave() = %v, %v", last, err)
	}
	waiting, stop := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer stop()
	if got, err := other.Wait(waiting); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("with one host left it ended with %+v, %v", got, err)
	}
	removed := 0
	remove := func() {
		removed++
		if err := os.Remove(d.at("records/run")); err != nil {
			t.Error(err)
		}
	}
	for i, want := range []bool{true, false} {
		if last, err := other.Leave(ctx, remove); last != want || err != nil {
			t.Errorf("Leave() %d = %v, %v, want %v", i, last, err, want)
		}
	}
	select {
	case <-other.Done():
	default:
		t.Error("the run goes on though its last host left")
	}
	if _, err := sandbox.Attach(d.at("records/run")); removed != 1 || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after %d removals Attach gave %v", removed, err)
	}
}

func TestNoHostCutsShortWhatAnotherSet(t *testing.T) {
	supported(t)
	d := newTree(t)
	run, err := startNamed(d, "run", "wait", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	other, err := sandbox.Attach(d.at("records/run"))
	if err != nil {
		t.Fatal(err)
	}
	until := func() uint64 {
		const word = 5
		raw, err := os.ReadFile(d.at("records/run"))
		if err != nil || len(raw) < 8*(word+1) {
			t.Fatalf("the record holds %d bytes, %v", len(raw), err)
		}
		return binary.NativeEndian.Uint64(raw[8*word:])
	}
	first := until()
	other.Grace(time.Hour)
	longer := until()
	run.Grace(0)
	if kept := until(); longer <= first || kept != longer {
		t.Errorf("the run may go on until %d, then %d, then %d, want it lengthened and kept", first, longer, kept)
	}
	if last, err := run.Leave(t.Context(), func() {}); last || err != nil {
		t.Errorf("Leave() = %v, %v", last, err)
	}
	if other.Grace(0); until() >= first {
		t.Error("the only host didn't shorten it")
	}
	if last, err := other.Leave(t.Context(), func() {}); !last || err != nil {
		t.Errorf("Leave() = %v, %v", last, err)
	}
}

func TestOfHostsThatLeaveAtOnceOneIsTheLast(t *testing.T) {
	supported(t)
	d := newTree(t)
	for i := range 50 {
		name := fmt.Sprint("run", i)
		run, err := startNamed(d, name, "wait", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		hosts := []*sandbox.Run{run}
		for range 4 {
			other, err := sandbox.Attach(d.at("records", name))
			if err != nil {
				t.Fatal(err)
			}
			hosts = append(hosts, other)
		}
		var all sync.WaitGroup
		lasts := make(chan bool, len(hosts))
		for _, h := range hosts {
			all.Go(func() {
				last, err := h.Leave(context.Background(), func() { lasts <- true })
				if err != nil {
					t.Errorf("leaving: %v, %v", last, err)
				}
			})
		}
		all.Wait()
		if len(lasts) != 1 {
			t.Fatalf("%d hosts were the last, want one", len(lasts))
		}
		select {
		case <-run.Done():
		case <-time.After(patience):
			t.Fatal("the run goes on though every host left")
		}
	}
}

func TestNoProcessOfTheHostKeepsItsLock(t *testing.T) {
	supported(t)
	d := newTree(t)
	c, output := shell(t, d, "ls -l /proc/self/fd; "+untilGo)
	s := begin(t, c, output)
	eventually(t, "it lists its descriptors", func() bool { return strings.Contains(s.text(t), " 1 -> ") })
	if strings.Contains(s.text(t), s.state) {
		t.Errorf("the command has the record open:\n%s", s.text(t))
	}
	out, err := exec.Command("/bin/ls", "-l", "/proc/self/fd").Output()
	if err != nil || strings.Contains(string(out), s.state) {
		t.Errorf("another child of the host has the record open: %v\n%s", err, out)
	}
	put(t, d.space("go"), "")
	s.wait(t)
}

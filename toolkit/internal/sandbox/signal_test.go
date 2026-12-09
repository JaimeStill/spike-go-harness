//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func TestSignalsWhileCommandsStart(t *testing.T) {
	err := sandbox.Check()
	if sandbox.Host().Check() != nil || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EBUSY) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	const starts, burst = 100, 20
	signals := []unix.Signal{unix.SIGURG, unix.SIGUSR1, unix.SIGPROF, unix.SIGWINCH, unix.SIGINT}
	received := make(chan os.Signal, 1)
	signal.Notify(received, unix.SIGUSR1, unix.SIGWINCH, unix.SIGINT)
	defer signal.Stop(received)
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Log(err)
	}
	defer pprof.StopCPUProfile()

	done := make(chan struct{})
	var load sync.WaitGroup
	defer load.Wait()
	defer close(done)
	for _, busy := range []func(){
		runtime.GC,
		func() { _ = unix.Kill(os.Getpid(), unix.SIGURG) },
		func() { _ = unix.Kill(os.Getpid(), unix.SIGUSR1) },
		func() { _ = fmt.Sprint(make([]int, 1000)) },
	} {
		load.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					busy()
				}
			}
		})
	}
	defer sandbox.SetCloned(func(pidfd int) {
		for range burst {
			for _, s := range signals {
				if err := unix.PidfdSendSignal(pidfd, s, nil, 0); err != nil && err != unix.ESRCH {
					t.Error(err)
				}
			}
		}
	})()
	dir := t.TempDir()
	output, err := os.Create(filepath.Join(dir, "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	for i := range starts {
		run, err := sandbox.Command{
			Path: "/bin/sh", Args: []string{"-c", "/bin/true; exit 3"}, Dir: "/", Output: output, State: filepath.Join(dir, fmt.Sprint("run", i)),
		}.Start()
		if err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		if got, err := run.Wait(t.Context()); err != nil || got.Code != 3 {
			t.Fatalf("command %d ended with %+v, %v", i, got, err)
		}
		if err := run.Stop(t.Context()); err != nil {
			t.Fatalf("stop %d: %v", i, err)
		}
	}
}

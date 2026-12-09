//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func TestAHostKilledAsItsSupervisorStartsLeavesARunToCollect(t *testing.T) {
	const name = "SANDBOX_TEST_KILLED_IN"
	if dir := os.Getenv(name); dir != "" {
		defer sandbox.SetCloned(func(int) {
			_ = unix.Kill(os.Getpid(), unix.SIGKILL)
			select {}
		})()
		output, err := os.Create(filepath.Join(dir, "output"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = sandbox.Command{
			Limits: sandbox.Limits{Space: filepath.Join(dir, "space")}, Path: "/bin/sh", Args: []string{"-c", "echo ran >>ran; echo one; exit 7"},
			Dir: filepath.Join(dir, "space"), Output: output, State: filepath.Join(dir, "run"), Grace: time.Minute,
		}.Start()
		t.Fatal("the host lived on:", err)
	}
	err := sandbox.Check()
	if sandbox.Host().Check() != nil || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EBUSY) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "space"), 0o700); err != nil {
			t.Fatal(err)
		}
		host := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
		host.Env = append(os.Environ(), name+"="+dir)
		if out, err := host.CombinedOutput(); err == nil || host.ProcessState.String() != "signal: killed" {
			t.Fatalf("the host ended with %v\n%s", err, out)
		}
		run, err := sandbox.Attach(filepath.Join(dir, "run"))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := run.Wait(t.Context()); err != nil || got != (sandbox.Result{Code: 7}) {
			t.Errorf("Wait() = %+v, %v", got, err)
		}
		if last, err := run.Leave(t.Context(), func() {}); !last || err != nil {
			t.Errorf("Leave() = %v, %v", last, err)
		}
		for file, want := range map[string]string{"space/ran": "ran\n", "output": "one\n"} {
			if got, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(got) != want {
				t.Errorf("%s holds %q, %v, want %q", file, got, err, want)
			}
		}
	}
}

func TestASupervisorKilledAsItStartsLosesTheRun(t *testing.T) {
	err := sandbox.Check()
	if sandbox.Host().Check() != nil || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EBUSY) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer sandbox.SetCloned(func(pidfd int) {
		if err := unix.PidfdSendSignal(pidfd, unix.SIGKILL, nil, 0); err != nil {
			t.Error(err)
		}
	})()
	for range 20 {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "space"), 0o700); err != nil {
			t.Fatal(err)
		}
		output, err := os.Create(filepath.Join(dir, "output"))
		if err != nil {
			t.Fatal(err)
		}
		run, err := sandbox.Command{
			Limits: sandbox.Limits{Space: filepath.Join(dir, "space")}, Path: "/bin/sleep", Args: []string{"2"},
			Dir: filepath.Join(dir, "space"), Output: output, State: filepath.Join(dir, "run"),
		}.Start()
		_ = output.Close()
		if err != nil {
			t.Fatalf("Start() = %v, want a run that is lost", err)
		}
		if got, err := run.Wait(t.Context()); !errors.Is(err, sandbox.ErrLost) {
			t.Errorf("Wait() = %+v, %v, want ErrLost", got, err)
		}
		if last, err := run.Leave(t.Context(), func() {}); !last || !errors.Is(err, sandbox.ErrLost) {
			t.Errorf("Leave() = %v, %v, want the last, and ErrLost", last, err)
		}
	}
}

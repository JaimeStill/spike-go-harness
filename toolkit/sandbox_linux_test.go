package toolkit_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func supported(t *testing.T) {
	t.Helper()
	err := sandbox.Check()
	if sandbox.Host().Check() != nil || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EBUSY) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
}

type kit struct {
	*toolkit.Toolkit
	home, project, records string
	space                  *os.Root
}

func (k kit) expand(path string) string {
	return strings.NewReplacer("HOME", k.home, "PROJECT", k.project, "SPACE", k.space.Name()).Replace(path)
}

func newKit(t *testing.T) kit {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	k := kit{home: filepath.Join(top, "home"), project: filepath.Join(top, "project"), records: filepath.Join(top, "records")}
	t.Setenv("HOME", k.home)
	own := filepath.Join(k.home, "agent/lab/one")
	for _, path := range []string{own, k.records, filepath.Join(k.project, "parent")} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		own + "/file", k.home + "/agent/lab/two/file", k.home + "/.ssh/key", k.home + "/.netrc", k.home + "/notes", k.home + "/code/file",
		k.project + "/file", k.project + "/src/file", k.project + "/closed/file", k.project + "/parent/closed/file", k.project + "/parent/file",
		top + "/elsewhere/aws/key",
	} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(secret), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for to, from := range map[string]string{
		top + "/elsewhere/aws": k.home + "/.aws", k.home + "/.ssh": own + "/keys", k.home + "/code/file": own + "/outside",
		k.project + "/closed": k.project + "/src/closed",
	} {
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	if k.Toolkit, err = toolkit.New(toolkit.Permissions{
		Write:    []string{k.project},
		Restrict: []string{k.project + "/closed", k.project + "/parent/closed", k.project + "/absent"},
	}); err != nil {
		t.Fatal(err)
	}
	if k.space, err = os.OpenRoot(own); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.space.Close() })
	return k
}

func (k kit) byTool(t *testing.T, operation, path string) error {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"path": path})
	if operation == "write" {
		raw, err = json.Marshal(map[string]any{"path": path, "content": "changed"})
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, declared := range k.Files() {
		if declared.Name == "fs_"+operation {
			_, err := declared.Run(t.Context(), tool.Call{Arguments: raw, Scratch: k.space})
			return err
		}
	}
	t.Fatalf("no tool fs_%s", operation)
	return nil
}

func (k kit) byCommand(t *testing.T, operation, path string) error {
	t.Helper()
	limits, err := k.Limits(k.space)
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.CreateTemp(k.records, "output")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	script := map[string]string{"read": `cat -- "$1" >/dev/null`, "write": `printf changed >"$1"`, "delete": `rm -- "$1"`}[operation]
	run, err := sandbox.Command{
		Limits: limits, Path: "/bin/sh", Args: []string{"-c", script, "sh", path}, Env: []string{"PATH=/usr/bin:/bin"},
		Dir: k.space.Name(), Output: output, State: output.Name() + ".run",
	}.Start()
	if err != nil {
		t.Fatal(err)
	}
	result, err := run.Wait(t.Context())
	if err := errors.Join(err, run.Stop(t.Context())); err != nil {
		t.Fatal(err)
	}
	if result.Code == 0 {
		return nil
	}
	said, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Errorf("%+v: %s", result, said)
}

type attempt struct {
	operation, path string
	byTool          bool
	byCommand       bool
}

func both(operation, path string, permitted bool) attempt {
	return attempt{operation, path, permitted, permitted}
}

var (
	agreed = []attempt{
		both("read", "SPACE/file", true),
		both("write", "SPACE/file", true),
		both("write", "SPACE/new", true),
		both("delete", "SPACE/file", true),
		both("read", "HOME/notes", true),
		both("write", "HOME/notes", false),
		both("write", "HOME/new", false),
		both("delete", "HOME/notes", false),
		both("read", "HOME/code/file", true),
		both("write", "SPACE/outside", false),
		both("read", "HOME/.ssh/key", false),
		both("write", "HOME/.ssh/key", false),
		both("write", "HOME/.ssh/new", false),
		both("delete", "HOME/.ssh/key", false),
		both("read", "SPACE/keys/key", false),
		both("read", "HOME/.netrc", false),
		both("write", "HOME/.pgpass", false),
		both("read", "HOME/.aws/key", false),
		both("read", "HOME/../elsewhere/aws/key", false),
		both("read", "HOME/agent/lab/two/file", false),
		both("write", "HOME/agent/lab/two/file", false),
		both("delete", "HOME/agent/lab/two/file", false),
		both("write", "HOME/agent/lab/new", false),
		both("read", "PROJECT/file", true),
		both("write", "PROJECT/file", true),
		both("read", "PROJECT/src/file", true),
		both("write", "PROJECT/src/file", true),
		both("write", "PROJECT/src/new", true),
		both("delete", "PROJECT/src/file", true),
		both("read", "PROJECT/closed/file", false),
		both("read", "PROJECT/src/closed/file", false),
		both("write", "PROJECT/closed/file", false),
		both("write", "PROJECT/closed/new", false),
		both("delete", "PROJECT/closed/file", false),
		both("write", "PROJECT/absent", false),
		both("read", "PROJECT/parent/closed/file", false),
		both("read", "/etc/passwd", true),
		both("write", "/etc/passwd", false),
	}
	commandsAreStricterBesideARestrictedPlace = []attempt{
		{"write", "PROJECT/new", true, false},
		{"delete", "PROJECT/file", true, false},
		{"write", "PROJECT/parent/new", true, false},
		{"delete", "PROJECT/parent/file", true, false},
	}
	commandsMayReadProc = []attempt{{"read", "/proc/self/status", false, true}}
)

func TestCommandsAndFileToolsAgree(t *testing.T) {
	supported(t)
	for _, a := range slices.Concat(agreed, commandsAreStricterBesideARestrictedPlace, commandsMayReadProc) {
		t.Run(a.operation+" "+a.path, func(t *testing.T) {
			k := newKit(t)
			if err := k.byTool(t, a.operation, k.expand(a.path)); (err == nil) != a.byTool {
				t.Errorf("by a file tool: %v, want it permitted: %v", err, a.byTool)
			}
			k = newKit(t)
			if err := k.byCommand(t, a.operation, k.expand(a.path)); (err == nil) != a.byCommand {
				t.Errorf("by a command: %v, want it permitted: %v", err, a.byCommand)
			}
		})
	}
}

func TestTheDirectoriesWhereCommandsAreStricter(t *testing.T) {
	supported(t)
	k := newKit(t)
	got, err := k.Fixed()
	if want := []string{k.project, k.project + "/parent"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Fixed() = %q, %v, want %q", got, err, want)
	}
}

func TestNetworkIsOffUnlessPermitted(t *testing.T) {
	k := newKit(t)
	for _, on := range []bool{false, true} {
		made, err := toolkit.New(toolkit.Permissions{Network: on})
		if err != nil {
			t.Fatal(err)
		}
		if limits, err := made.Limits(k.space); err != nil || limits.Network != on {
			t.Errorf("with Network %v the limits have %v, %v", on, limits.Network, err)
		}
	}
}

func TestCommandsAndFileToolsAgreeAtAnotherMount(t *testing.T) {
	const name = "TOOLKIT_TEST_ALIAS"
	if os.Getenv(name) == "" {
		supported(t)
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		child := exec.CommandContext(t.Context(), self, "-test.run=^TestCommandsAndFileToolsAgreeAtAnotherMount$", "-test.v")
		child.Env = append(os.Environ(), name+"=1")
		child.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
			UidMappings: []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}},
		}
		out, err := child.CombinedOutput()
		if errors.Is(err, syscall.EPERM) || strings.Contains(string(out), "can't mount:") {
			t.Skipf("this system gives the test no mounts of its own: %v\n%s", err, out)
		}
		if err != nil || !strings.Contains(string(out), "mounted and agreed") {
			t.Errorf("%v\n%s", err, out)
		}
		return
	}
	k := newKit(t)
	again := filepath.Join(filepath.Dir(k.home), "the home again")
	if err := os.Mkdir(again, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mount(k.home, again, "", syscall.MS_BIND, ""); err != nil {
		fmt.Println("can't mount:", err)
		return
	}
	defer func() { _ = syscall.Unmount(again, syscall.MNT_DETACH) }()
	for path, permitted := range map[string]bool{"notes": true, ".ssh/key": false, ".netrc": false, "agent/lab/two/file": false} {
		path = filepath.Join(again, path)
		byTool, byCommand := k.byTool(t, "read", path), k.byCommand(t, "read", path)
		if (byTool == nil) != permitted || (byCommand == nil) != permitted {
			t.Errorf("%s: by a file tool %v, and by a command %v, want it permitted: %v", path, byTool, byCommand, permitted)
		}
	}
	fmt.Println("mounted and agreed")
}

func TestWithoutTheKernelsSupportThereIsNoCommandTool(t *testing.T) {
	k := newKit(t)
	defer toolkit.SetSupported(func() error { return sandbox.Kernel{OS: "linux", Arch: "amd64", Landlock: 5}.Check() })()
	if made, err := k.Command(); err == nil || made.Run != nil || !strings.Contains(err.Error(), "Landlock is version 5") {
		t.Errorf("Command() = %+v, %v, want the kernel's reason", made, err)
	}
	if err := k.byTool(t, "write", k.space.Name()+"/new"); err != nil {
		t.Errorf("a file tool: %v", err)
	}
}

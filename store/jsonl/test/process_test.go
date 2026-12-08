//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package jsonl_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

const childEnv = "JSONL_TEST_CHILD"

var children = map[string]func(s *jsonl.Store, args []string) error{
	"append":      childAppend,
	"contend":     childContend,
	"append-big":  childAppendBig,
	"fill-disk":   childFillDisk,
	"put-forever": childPutForever,
	"churn":       childChurn,
}

func TestMain(m *testing.M) {
	name, ok := os.LookupEnv(childEnv)
	if !ok {
		os.Exit(m.Run())
	}
	s, err := jsonl.Open(os.Args[1])
	if err == nil {
		err = children[name](s, os.Args[2:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command(t *testing.T, child, dir string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{dir}, args...)...)
	cmd.Env = append(os.Environ(), childEnv+"="+child, "GORACE=atexit_sleep_ms=0")
	cmd.Stderr = os.Stderr
	return cmd
}

func output(t *testing.T, child, dir string, args ...string) string {
	t.Helper()
	out, err := command(t, child, dir, args...).Output()
	if err != nil {
		t.Fatalf("child %s: %v", child, err)
	}
	return string(out)
}

func start(t *testing.T, child, dir string, args ...string) (cmd *exec.Cmd, stdin io.WriteCloser) {
	t.Helper()
	cmd = command(t, child, dir, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, stdin
}

func kill(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("the child ended with %v before it was killed", err)
	}
}

func childAppend(s *jsonl.Store, args []string) error {
	at, err := strconv.Atoi(args[0])
	if err != nil {
		return err
	}
	_, err = s.Streams().Append(context.Background(), "a", store.Position(at), note(at+1))
	if errors.Is(err, store.ErrConflict) {
		_, err = fmt.Print("conflict")
		return err
	}
	if err == nil {
		_, err = fmt.Print("stored")
	}
	return err
}

func TestConflictAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	add(t, s, "a", 0, note(1))
	for _, c := range []struct{ at, want string }{{"0", "conflict"}, {"2", "conflict"}, {"1", "stored"}, {"1", "conflict"}} {
		if got := output(t, "append", dir, c.at); got != c.want {
			t.Errorf("another process's append at %s: %s, want %s", c.at, got, c.want)
		}
	}
	if _, err := s.Streams().Append(t.Context(), "a", 1, note(9)); !errors.Is(err, store.ErrConflict) {
		t.Errorf("an append at a position another process passed = %v, want ErrConflict", err)
	}
	add(t, s, "a", 2, note(3))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	holds(t, open(t, dir), "a", "1", "2", "3")
}

const (
	contendingProcesses = 4
	contendingWriters   = 4
	contendingAppends   = 15
)

func childContend(s *jsonl.Store, args []string) error {
	if _, err := io.ReadAll(os.Stdin); err != nil {
		return err
	}
	errs := make([]error, contendingWriters)
	var group sync.WaitGroup
	for w := range errs {
		group.Go(func() { errs[w] = contend(s.Streams(), fmt.Sprintf("%s-%d", args[0], w)) })
	}
	group.Wait()
	return errors.Join(errs...)
}

func contend(streams store.Streams, writer string) error {
	ctx := context.Background()
	var at store.Position
	for n := 0; n < contendingAppends; {
		batch := make([]store.Record, n%3+1)
		for i := range batch {
			batch[i] = store.Record{Kind: "note", Version: 1, Payload: fmt.Appendf(nil, `"%s %d %d/%d"`, writer, n, i+1, len(batch))}
		}
		_, err := streams.Append(ctx, "a", at, batch...)
		if err == nil {
			n++
		} else if !errors.Is(err, store.ErrConflict) {
			return err
		}
		for r, err := range streams.Read(ctx, "a", at) {
			if err != nil {
				return err
			}
			if r.Position != at+1 {
				return fmt.Errorf("read position %d after %d", r.Position, at)
			}
			at = r.Position
		}
	}
	return nil
}

func TestWritersAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	var running []*exec.Cmd
	var gates []io.Closer
	for p := range contendingProcesses {
		cmd, stdin := start(t, "contend", dir, fmt.Sprint(p))
		running, gates = append(running, cmd), append(gates, stdin)
	}
	for _, gate := range gates {
		if err := gate.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range running {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("a writing process: %v", err)
		}
	}
	got, err := read(t, s, "a")
	if err != nil {
		t.Fatal(err)
	}
	next := map[string]int{}
	for len(got) > 0 {
		var writer string
		var n, i, size int
		if _, err := fmt.Sscanf(strings.Trim(got[0], `"`), "%s %d %d/%d", &writer, &n, &i, &size); err != nil {
			t.Fatal(err)
		}
		if i != 1 || n != next[writer] || len(got) < size {
			t.Fatalf("found %s, want the first record of append %d of %s", got[0], next[writer], writer)
		}
		for i := range size {
			if want := fmt.Sprintf(`"%s %d %d/%d"`, writer, n, i+1, size); got[i] != want {
				t.Fatalf("found %s inside an append, want %s", got[i], want)
			}
		}
		next[writer]++
		got = got[size:]
	}
	if len(next) != contendingProcesses*contendingWriters {
		t.Errorf("%d writers' appends are stored, want %d", len(next), contendingProcesses*contendingWriters)
	}
	for writer, n := range next {
		if n != contendingAppends {
			t.Errorf("%d appends of %s are stored, want %d", n, writer, contendingAppends)
		}
	}
}

func childAppendBig(s *jsonl.Store, _ []string) error {
	big := store.Record{Kind: "note", Version: 1, Payload: []byte(`"` + strings.Repeat("x", 4<<20) + `"`)}
	for at := store.Position(0); ; {
		position, err := s.Streams().Append(context.Background(), "a", at, big, note(0))
		if err != nil {
			return err
		}
		at = position
		if _, err := fmt.Println(at); err != nil {
			return err
		}
	}
}

func TestKilledDuringAppend(t *testing.T) {
	for round := range 4 {
		dir := t.TempDir()
		s := open(t, dir)
		cmd := command(t, "append-big", dir)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(stdout)
		if !lines.Scan() {
			t.Fatal("the writing process stored nothing")
		}
		info, err := os.Stat(streamFile(dir, "a"))
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, "the next append to grow the file", func() bool {
			now, err := os.Stat(streamFile(dir, "a"))
			if err != nil {
				t.Fatal(err)
			}
			return now.Size() > info.Size()+int64(round)<<20
		})
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		acknowledged := lines.Text()
		for lines.Scan() {
			acknowledged = lines.Text()
		}
		_ = cmd.Wait()

		got, err := read(t, s, "a")
		if err != nil {
			t.Fatalf("reading after the writer was killed: %v", err)
		}
		if want, err := strconv.Atoi(acknowledged); err != nil || len(got) < want || len(got)%2 != 0 {
			t.Errorf("after the writer was killed the stream has %d records, want whole appends of 2, at least %s", len(got), acknowledged)
		}
		add(t, s, "a", store.Position(len(got)), note(7))
		if after, err := read(t, s, "a"); err != nil || !slices.Equal(after, append(got, "7")) {
			t.Errorf("the append after the writer was killed left %d records, %v; want %d", len(after), err, len(got)+1)
		}
	}
}

func childFillDisk(s *jsonl.Store, _ []string) error {
	ctx := context.Background()
	if _, err := s.Streams().Append(ctx, "a", 0, note(1)); err != nil {
		return err
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 100_000, Max: 100_000}); err != nil {
		return err
	}
	big := store.Record{Kind: "note", Version: 1, Payload: []byte(`"` + strings.Repeat("x", 200_000) + `"`)}
	for _, stream := range []string{"a", "b"} {
		at := store.Position(0)
		if stream == "a" {
			at = 1
		}
		if _, err := s.Streams().Append(ctx, stream, at, note(8), big); !errors.Is(err, syscall.EFBIG) {
			return fmt.Errorf("an append to %s over the size limit = %v, want EFBIG", stream, err)
		}
	}
	if err := s.Blobs().Put(ctx, "a", strings.NewReader(string(big.Payload))); !errors.Is(err, syscall.EFBIG) {
		return fmt.Errorf("a put over the size limit = %v, want EFBIG", err)
	}
	return nil
}

func TestWriteFailsPartway(t *testing.T) {
	dir := t.TempDir()
	output(t, "fill-disk", dir)
	if got := readFile(t, streamFile(dir, "a")); strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") {
		t.Errorf("a failed write left %d bytes, want only the line before it", len(got))
	}
	s := open(t, dir)
	if got := list(t, s); !slices.Equal(got, []string{"a"}) {
		t.Errorf("List = %q, want no stream whose only append failed", got)
	}
	add(t, s, "a", 1, note(2))
	add(t, s, "b", 0, note(1))
	holds(t, s, "a", "1", "2")
	holds(t, s, "b", "1")
	if _, err := s.Blobs().Open(t.Context(), "a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Open of a blob whose put failed = %v, want ErrNotFound", err)
	}
}

func childPutForever(s *jsonl.Store, _ []string) error {
	return s.Blobs().Put(context.Background(), "a", os.Stdin)
}

func TestKilledDuringPut(t *testing.T) {
	dir := t.TempDir()
	cmd, stdin := start(t, "put-forever", dir)
	if _, err := io.WriteString(stdin, "half of it"); err != nil {
		t.Fatal(err)
	}
	temporaries := func() []string {
		files, err := filepath.Glob(filepath.Join(dir, "tmp", "*"))
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	eventually(t, "the put to write half of its body", func() bool {
		files := temporaries()
		return len(files) == 1 && readFile(t, files[0]) == "half of it"
	})
	s := open(t, dir)
	if len(temporaries()) != 1 {
		t.Error("opening the store removed the file of a put under way")
	}
	kill(t, cmd)
	for range 2 {
		if _, err := s.Blobs().Open(t.Context(), "a"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Open of a blob half put = %v, want ErrNotFound", err)
		}
		s = open(t, dir)
		if left := temporaries(); len(left) != 0 {
			t.Errorf("opening the store left %q of a killed put", left)
		}
	}
	if err := s.Blobs().Put(t.Context(), "a", strings.NewReader("whole")); err != nil {
		t.Fatal(err)
	}
	if got := load(t, s, "a"); got != "whole" {
		t.Errorf("the blob holds %q", got)
	}
}

func childChurn(s *jsonl.Store, args []string) error {
	ctx := context.Background()
	for n := range 100 {
		name := fmt.Sprintf("x/y/%s-%d", args[0], n)
		if _, err := s.Streams().Append(ctx, name, 0, note(n)); err != nil {
			return err
		}
		if err := s.Blobs().Put(ctx, name, strings.NewReader(name)); err != nil {
			return err
		}
		if _, err := s.Streams().Append(ctx, name, 1, note(n)); err != nil {
			return fmt.Errorf("an acknowledged append is gone: %w", err)
		}
		for _, err := range s.Streams().List(ctx, "x/") {
			if err != nil {
				return err
			}
		}
		if err := errors.Join(s.Streams().Delete(ctx, name), s.Blobs().Delete(ctx, name)); err != nil {
			return err
		}
	}
	return nil
}

func TestDirectoriesComeAndGoAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	var running []*exec.Cmd
	for p := range 4 {
		cmd, _ := start(t, "churn", dir, fmt.Sprint(p))
		running = append(running, cmd)
	}
	for _, cmd := range running {
		if err := cmd.Wait(); err != nil {
			t.Errorf("a process creating and deleting: %v", err)
		}
	}
	for _, top := range []string{"streams", "blobs"} {
		if left, err := os.ReadDir(filepath.Join(dir, top)); err != nil || len(left) != 0 {
			t.Errorf("%s holds %v, %v; want nothing", top, left, err)
		}
	}
}

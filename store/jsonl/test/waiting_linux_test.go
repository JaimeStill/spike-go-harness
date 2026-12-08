package jsonl_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
)

func TestAppendWaitingOnRemovedFile(t *testing.T) {
	const one = `{"records":[{"kind":"note","version":1,"payload":1}],"position":1}` + "\n"
	for name, c := range map[string]struct {
		before, recreated string
		at                store.Position
		conflicts         bool
		want              []string
	}{
		"removed":                         {before: one, at: 1, conflicts: true},
		"removed with no record yet":      {before: "", at: 0, want: []string{"9"}},
		"recreated at the same position":  {before: one, recreated: strings.Replace(one, `"payload":1`, `"payload":5`, 1), at: 1, want: []string{"5", "9"}},
		"recreated at another position":   {before: "", recreated: one, at: 0, conflicts: true, want: []string{"1"}},
		"recreated with no record so far": {before: one, recreated: "{", at: 1, conflicts: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			file := streamFile(dir, "a")
			writeFile(t, file, c.before)
			release := lockFile(t, file)
			done := make(chan error, 1)
			go func() {
				_, err := s.Streams().Append(t.Context(), "a", c.at, note(9))
				done <- err
			}()
			awaitWaiter(t, file)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if c.recreated != "" {
				writeFile(t, file, c.recreated)
			}
			release()
			err := <-done
			if c.conflicts != errors.Is(err, store.ErrConflict) || !c.conflicts && err != nil {
				t.Errorf("Append = %v, want a conflict: %v", err, c.conflicts)
			}
			holds(t, s, "a", c.want...)
		})
	}
}

func TestDeleteWaitsForAppend(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	add(t, s, "a", 0, note(1))
	file := streamFile(dir, "a")
	release := lockFile(t, file)
	done := make(chan error, 1)
	go func() { done <- s.Streams().Delete(t.Context(), "a") }()
	awaitWaiter(t, file)
	if _, err := os.Stat(file); err != nil {
		t.Errorf("while another holds the stream, its file's Stat = %v, want it there", err)
	}
	release()
	if err := <-done; err != nil {
		t.Error(err)
	}
	holds(t, s, "a")
}

func awaitWaiter(t *testing.T, file string) {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	inode := fmt.Sprintf(":%d ", info.Sys().(*syscall.Stat_t).Ino)
	eventually(t, "a call to wait for the lock of "+file, func() bool {
		for line := range strings.Lines(readFile(t, "/proc/locks")) {
			if strings.Contains(line, "-> FLOCK") && strings.Contains(line, inode) {
				return true
			}
		}
		return false
	})
}

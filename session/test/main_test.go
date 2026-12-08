package session_test

import (
	"os"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
)

func TestMain(m *testing.M) {
	zone, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		panic(err)
	}
	time.Local = zone
	jsonltest.Main(children, func() int { return run(m) })
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "session-test-")
	if err == nil {
		err = os.Setenv("TMPDIR", dir)
	}
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	return m.Run()
}

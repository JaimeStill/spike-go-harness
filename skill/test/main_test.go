package skill_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
)

var children = map[string]jsonltest.Child{"copy": copyChild, "crash": crashChild, "read": readChild}

func TestMain(m *testing.M) {
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		if err := os.Setenv(name, filepath.Join(os.TempDir(), "no-home-for-skill-tests")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	jsonltest.Main(children, m.Run)
}

package slides_test

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the sample pages in testdata from their sources")

func TestTheSamplePagesAreWhatShowMakes(t *testing.T) {
	sources, err := filepath.Glob("testdata/*.slides.md")
	if err != nil || len(sources) == 0 {
		t.Fatalf("the sources in testdata are %q, %v, want at least one", sources, err)
	}
	for _, source := range sources {
		t.Run(filepath.Base(source), func(t *testing.T) {
			file, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			page, sample := show(t, string(file)), source+".html"
			if *update {
				if err := os.WriteFile(sample, []byte(page), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			was, err := os.ReadFile(sample)
			if err != nil {
				t.Error(err)
			}
			if string(was) != page {
				t.Errorf("%s isn't the page that Show makes of its source now; rewrite the samples, from the repository's root, "+
					"with: go test ./documents/canvas/test ./documents/slides/test -run TestTheSamplePages -update", sample)
			}
		})
	}
}

package toolkit_test

import (
	"embed"
	"encoding/json/jsontext"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

//go:embed testdata/skills
var embedded embed.FS

func TestACommandRunsAnEmbeddedSkillsScriptFromItsCopyAndCantChangeIt(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	skills, err := fs.Sub(embedded, "testdata/skills")
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(f.home, ".cache", "lab's own", "skills")
	library, err := skill.New("lab", []skill.Named{{Name: "lab", Source: skill.FS(skills)}}, skill.Options{Cache: cache})
	if err != nil {
		t.Fatal(err)
	}
	load := func() (dir, script string) {
		answer, err := library.Answer(t.Context(), f.session, nil)
		if err != nil {
			t.Fatal(err)
		}
		offered, err := answer.Tools.Tools(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(offered, func(o tool.Tool) bool { return o.Name == "skill_load" })
		loaded, err := offered[i].Run(t.Context(), tool.Call{Arguments: jsontext.Value(`{"name":"lab:greet"}`)})
		if err != nil {
			t.Fatal(err)
		}
		text := loaded.Parts[0].(protocol.InputText).Text
		found := regexp.MustCompile(`(?m)^The skill's directory: (.+)$`).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("the load gives no directory: %q", text)
		}
		scripts := regexp.MustCompile(`(?m)^Its scripts, .+:\n- (.+)$`).FindStringSubmatch(text)
		if scripts == nil {
			t.Fatalf("the load lists no script: %q", text)
		}
		return found[1], scripts[1]
	}
	dir, script := load()
	a := f.inAnswer(t)
	is(t, "the script's output", a.sh(t, script+" Ada", 60), "Good morning, Ada\n")

	before, err := os.ReadFile(filepath.Join(dir, "scripts", "words.sh"))
	if err != nil {
		t.Fatal(err)
	}
	a.sh(t, `cd "`+dir+`"/scripts; echo greeting=Changed >words.sh; echo x >more.sh; rm greet.sh; mv ../scripts ../moved; mkdir "`+cache+`"/acme; :`, 60)
	after, err := os.ReadFile(filepath.Join(dir, "scripts", "words.sh"))
	if err != nil || string(after) != string(before) {
		t.Errorf("a command changed the copy: %q, error %v", after, err)
	}
	only(t, filepath.Join(dir, "scripts"), "greet.sh", "words.sh")
	only(t, cache, "_")
}

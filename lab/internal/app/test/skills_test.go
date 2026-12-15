package app_test

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/app"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config/configtest"
	"github.com/JaimeStill/spike-go-harness/lab/skills"
)

const artifactPage = "harness-lab:artifact-page"

var skillDirectory = regexp.MustCompile(`(?m)^The skill's directory: (.+)$`)

func arguments(t *testing.T, args map[string]string) string {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func loading(t *testing.T, name string) fcall {
	t.Helper()
	return fcall{"skill_load", arguments(t, map[string]string{"name": name})}
}

func commanding(t *testing.T, command string) fcall {
	t.Helper()
	return fcall{"run_command", arguments(t, map[string]string{"command": command, "description": "Runs it"})}
}

func writeSkill(t *testing.T, dir, name, description, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatal(err)
	}
	text := "---\nname: " + name + "\ndescription: " + description + "\n---\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func instructed(req aitest.ChatRequest) string {
	if len(req.Messages) == 0 || req.Messages[0].Role != "system" {
		return ""
	}
	return req.Messages[0].Text
}

func approve(t *testing.T, s *stream, addr, id string) {
	t.Helper()
	got := s.until(t, "the answer to wait", settled(t, id, chat.Waiting))
	pending := stateOf(t, got[len(got)-1]).Pending
	if len(pending) != 1 || pending[0].Tool != "run_command" {
		t.Fatalf("the answer waits on %+v, want the command", pending)
	}
	if code, body := decide(t, addr, id, chat.Decision{Entry: pending[0].Entry, Approve: true}); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
}

func lastTool(req aitest.ChatRequest) string {
	texts := toolText(req)
	if len(texts) == 0 {
		return ""
	}
	return texts[len(texts)-1]
}

func TestSkills_TheShippedOneLoadsAndItsScriptRunsFromACopyNoCommandCanChange(t *testing.T) {
	sandboxed(t)
	seen := &requests{}
	var dir string
	cfg := model(t, func(req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		last := req.Messages[len(req.Messages)-1]
		switch {
		case last.Text == "Write a page":
			return calling(t, loading(t, "artifact-page"))
		case last.Role == "tool" && skillDirectory.MatchString(last.Text):
			dir = skillDirectory.FindStringSubmatch(last.Text)[1]
			return calling(t, fcall{"fs_write", `{"path":"page.html","content":"<script src=https://cdnjs.cloudflare.com/ajax/libs/d3/7.9.0/d3.min.js></script>\n<img src=chart.png>"}`})
		case last.Role == "tool" && strings.Contains(last.Text, "page.html"):
			return calling(t, commanding(t, dir+"/scripts/outside-files.sh page.html; echo changed >>"+dir+"/SKILL.md; touch "+dir+"/new; rm "+dir+"/scripts/outside-files.sh; :"))
		}
		return aitest.ChatReply{Text: "Done."}
	})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Write a page")
	approve(t, s, addr, sum.ID)
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	if rel, err := filepath.Rel(cfg.Skills.Cache, dir); err != nil || !filepath.IsLocal(rel) {
		t.Fatalf("the skill runs in %q, want a copy in the configured cache, %s", dir, cfg.Skills.Cache)
	}
	reqs := seen.all()
	out := lastTool(reqs[len(reqs)-1])
	for _, want := range []string{"line 1: script https://cdnjs.cloudflare.com/ajax/libs/d3/7.9.0/d3.min.js\n", "line 2: image chart.png\n", "Outside files found: 2.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the script's output is %q, want it to hold %q", out, want)
		}
	}
	err := fs.WalkDir(skills.Files(), "artifact-page", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		want, err := fs.ReadFile(skills.Files(), name)
		if err != nil {
			return err
		}
		if got, err := os.ReadFile(filepath.Join(dir, strings.TrimPrefix(name, "artifact-page/"))); err != nil || string(got) != string(want) {
			t.Errorf("after the command the copy's %s isn't the skill's, error %v", name, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); err == nil {
		t.Error("the command added a file to the copy")
	}

	thread := readThread(t, addr, sum.ID)
	if got := outcomesOf(thread.Items); !slices.Equal(got, []string{chat.Ran, chat.Ran, chat.Ran}) {
		t.Errorf("the outputs' outcomes = %q, want each call Ran, the load with them", got)
	}
	for i, req := range reqs {
		if !strings.Contains(instructed(req), "- "+artifactPage+": ") || !slices.Contains(offered(t, req), "skill_load") {
			t.Errorf("request %d has the instructions %q and the tools %q, want the skills in both", i+1, instructed(req), offered(t, req))
		}
	}
}

func TestSkills_TheShippedOneNamesTheSitesTheViewerAllowsAndNoOther(t *testing.T) {
	a := app.New(configtest.Config(t), io.Discard)
	sys, err := a.Graph().Build(a.Nodes().Client)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	sys.Get(a.Nodes().Client).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	m := appConfigElement.FindStringSubmatch(rec.Body.String())
	if m == nil {
		t.Fatalf("the shell carries no #app-config:\n%s", rec.Body)
	}
	listed := decode[struct {
		Libraries []string `json:"libraries"`
	}](t, []byte(m[1])).Libraries
	named := map[string]bool{}
	err = fs.WalkDir(skills.Files(), ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(name) != ".md" {
			return err
		}
		text, err := fs.ReadFile(skills.Files(), name)
		for _, url := range regexp.MustCompile("https?://[^\\s\"'`)]+").FindAllString(string(text), -1) {
			i := slices.IndexFunc(listed, func(site string) bool { return strings.HasPrefix(url, site) })
			if i < 0 {
				t.Errorf("%s names %s, which the viewer doesn't load", name, url)
				continue
			}
			named[listed[i]] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) == 0 || len(named) != len(listed) {
		t.Errorf("the skill names %v of the sites the viewer allows, %q; want each", named, listed)
	}
}

func TestSkills_TheShippedOneGivesTheViewersLimit(t *testing.T) {
	source, err := os.ReadFile(filepath.FromSlash("../../../client/src/components/artifact-viewer.ts"))
	if err != nil {
		t.Fatal(err)
	}
	limit := regexp.MustCompile(`TEXT_LIMIT = ([0-9_]+);`).FindSubmatch(source)
	if limit == nil {
		t.Fatal("the viewer has no TEXT_LIMIT")
	}
	text, err := fs.ReadFile(skills.Files(), "artifact-page/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(string(limit[1]), "_", ",") + " bytes"; !strings.Contains(string(text), want) {
		t.Errorf("the skill doesn't say %q, the most text the viewer shows", want)
	}
}

func TestSkills_AConfiguredDirectorysEditReachesTheModelWithTheNextMessage(t *testing.T) {
	seen := &requests{}
	dir := t.TempDir()
	writeSkill(t, dir, "brew", "Makes tea.", "Steep it for three minutes.")
	cfg := model(t, script(t, seen, map[string][]fcall{"Make tea": {loading(t, "kitchen:brew")}}))
	cfg.Skills.Sources = []config.SkillSource{{Name: "kitchen", Vendor: "acme", Dir: dir}}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "Make tea")
	first := seen.all()
	if got := instructed(first[0]); !strings.Contains(got, "\n- "+artifactPage+": ") || !strings.Contains(got, "\n- kitchen:brew: Makes tea.\n") {
		t.Errorf("the model is told %q, want both sources' skills", got)
	}
	if out := lastTool(first[1]); !strings.Contains(out, "three minutes") || !strings.Contains(out, "The skill's directory: "+filepath.Join(dir, "brew")+"\n") {
		t.Errorf("the load returns %q, want the skill's text and its own directory", out)
	}

	writeSkill(t, dir, "brew", "Makes tea.", "Steep it for five minutes.")
	answered(t, s, addr, sum.ID, "And another")
	reqs := seen.all()
	if out := lastTool(reqs[len(reqs)-1]); !strings.Contains(out, "five minutes") || !strings.Contains(out, "replaces its text") {
		t.Errorf("after the edit the model's last output is %q, want the skill's new text", out)
	}
	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !slices.Equal(got, []string{chat.Ran, chat.Ran}) {
		t.Errorf("the outputs' outcomes = %q, want the load and the load again, each Ran", got)
	}
	answered(t, s, addr, sum.ID, "One more")
	if reqs := seen.all(); len(toolText(reqs[len(reqs)-1])) != 2 {
		t.Errorf("with no other edit the model has %d outputs, want the two", len(toolText(reqs[len(reqs)-1])))
	}
}

func TestSkills_AChangedOneIsLoadedAgainAheadOfAHandoff(t *testing.T) {
	seen, described := &requests{}, &requests{}
	dir := t.TempDir()
	writeSkill(t, dir, "brew", "Makes tea.", "Steep it for three minutes.")
	cfg := model(t, script(t, seen, map[string][]fcall{"Make tea": {loading(t, "kitchen:brew")}}))
	describing(t, cfg, described)
	cfg.Skills.Sources = []config.SkillSource{{Name: "kitchen", Dir: dir}}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "Make tea")
	writeSkill(t, dir, "brew", "Makes tea.", "Steep it for five minutes.")
	before := len(readThread(t, addr, sum.ID).Items)
	post(t, addr, sum.ID, chat.Message{Text: "Is this tea?", Images: []string{pngOf(t, 1000)}})
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	var kinds []string
	for _, item := range readThread(t, addr, sum.ID).Items[before:] {
		kind, _ := item["type"].(string)
		if name, ok := item["name"].(string); ok {
			kind = name
		}
		kinds = append(kinds, kind)
	}
	if want := []string{"message", "skill_load", "function_call_output", "describe_image", "function_call_output", "message"}; !slices.Equal(kinds, want) {
		t.Errorf("the answer stored %q, want %q", kinds, want)
	}
}

func TestSkills_AForkAndAContinuedAnswerHaveThem(t *testing.T) {
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{
		"Load it": {loading(t, artifactPage)},
		"Read it": {{"skill_read", `{"name":"` + artifactPage + `","path":"references/libraries.md"}`}},
	}))
	unfinished := crashed(t, cfg.Data.Dir, "Read it")
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	s := follow(t, addr, "")
	if code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+unfinished+"/continue", nil); code != http.StatusAccepted {
		t.Fatalf("POST continue = %d %s, want 202", code, body)
	}
	s.until(t, "the continued answer to end", settled(t, unfinished, chat.Done))
	reqs := seen.all()
	if out := lastTool(reqs[len(reqs)-1]); !strings.Contains(instructed(reqs[0]), artifactPage) || !strings.Contains(out, "isn't loaded") {
		t.Errorf("the continued answer is told %q and reads %q, want the skills, and to load one first", instructed(reqs[0]), out)
	}

	sum := createSession(t, addr)
	answered(t, s, addr, sum.ID, "Load it")
	thread := readThread(t, addr, sum.ID)
	code, body := fork(t, addr, sum.ID, chat.Fork{Entry: entryOf(t, thread.Items, "assistant: Done.")})
	if code != http.StatusCreated {
		t.Fatalf("POST forks = %d %s, want 201", code, body)
	}
	copied := decode[chat.Summary](t, body)
	answered(t, s, addr, copied.ID, "Read it")
	reqs = seen.all()
	if out := lastTool(reqs[len(reqs)-1]); !strings.Contains(out, "# Loading a library") {
		t.Errorf("in the fork the model reads %q, want the loaded skill's reference", out)
	}
}

func TestSkills_AMissingDirectoryIsReportedAndStopsNothing(t *testing.T) {
	seen := &requests{}
	missing := filepath.Join(t.TempDir(), "none")
	cfg := model(t, script(t, seen, map[string][]fcall{"Load it": {loading(t, artifactPage)}}))
	cfg.Skills.Sources = []config.SkillSource{{Name: "kitchen", Dir: missing}}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	answered(t, follow(t, addr, ""), addr, sum.ID, "Load it")

	reqs := seen.all()
	if got := instructed(reqs[0]); !strings.Contains(got, artifactPage) || !strings.Contains(got, "unavailable now: kitchen.") || strings.Contains(got, missing) {
		t.Errorf("the model is told %q, want the shipped skill, and only the name of the source that isn't there", got)
	}
	if out := lastTool(reqs[len(reqs)-1]); !strings.Contains(out, "# Artifact page") {
		t.Errorf("the shipped skill's load returns %q, want its text", out)
	}
	logged := regexp.MustCompile(`level=WARN msg="[^"]*skill[^"]*" session=` + sum.ID + ` source=kitchen skill="" error="[^"]*` + regexp.QuoteMeta(missing))
	if !logged.MatchString(r.log.String()) {
		t.Errorf("the log is %s, want the missing directory under the session's id", r.log)
	}
}

func TestSkills_AFaultOfTheCacheIsLoggedWithNoneOfTheSkillsText(t *testing.T) {
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{"Load it": {loading(t, artifactPage)}}))
	if err := os.WriteFile(cfg.Skills.Cache, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	answered(t, follow(t, addr, ""), addr, sum.ID, "Load it")

	reqs := seen.all()
	if out := lastTool(reqs[len(reqs)-1]); !strings.Contains(out, "# Artifact page") || !strings.Contains(out, "its scripts can't be run") {
		t.Errorf("the load returns %q, want the skill's text, and that its scripts can't be run", out)
	}
	if want := "session=" + sum.ID + " source=harness-lab skill=artifact-page error="; !strings.Contains(r.log.String(), want) {
		t.Errorf("the log is %s, want %q", r.log, want)
	}
	if strings.Contains(r.log.String(), "sealed frame") || strings.Contains(r.log.String(), "Writes an HTML page") {
		t.Errorf("the log holds the skill's text: %s", r.log)
	}
}

func TestSkills_TheCacheIsTheUsersWhenNoneIsConfigured(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{"Load it": {loading(t, artifactPage)}}))
	cfg.Skills.Cache = ""
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	answered(t, follow(t, addr, ""), addr, sum.ID, "Load it")
	reqs := seen.all()
	if want := "The skill's directory: " + filepath.Join(os.Getenv("HOME"), ".cache", "harness-lab", "skills") + "/"; !strings.Contains(lastTool(reqs[len(reqs)-1]), want) {
		t.Errorf("the load returns %q, want %q", lastTool(reqs[len(reqs)-1]), want)
	}
}

func TestSkills_ARelativePathIsInTheWorkingDirectory(t *testing.T) {
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{
		"Load one": {loading(t, artifactPage)}, "Load the other": {loading(t, "kitchen:brew")},
	}))
	dir := t.TempDir()
	t.Chdir(dir)
	writeSkill(t, dir, filepath.Join("shelf", "brew"), "Makes tea.", "Steep it.")
	cfg.Skills = config.SkillsConfig{Cache: "cache", Sources: []config.SkillSource{{Name: "kitchen", Dir: "shelf"}}}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	for text, want := range map[string]string{"Load one": filepath.Join(dir, "cache") + "/", "Load the other": filepath.Join(dir, "shelf", "brew") + "\n"} {
		answered(t, s, addr, sum.ID, text)
		reqs := seen.all()
		if out := lastTool(reqs[len(reqs)-1]); !strings.Contains(out, "The skill's directory: "+want) {
			t.Errorf("%q returns %q, want its directory in %s", text, out, want)
		}
	}
}

func TestSkills_ABadConfigurationRefusesToStart(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	home := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	named := func(names ...string) config.SkillsConfig {
		cfg := config.SkillsConfig{Cache: filepath.Join(t.TempDir(), "skills")}
		for _, name := range names {
			cfg.Sources = append(cfg.Sources, config.SkillSource{Name: name, Dir: home})
		}
		return cfg
	}
	vendor := named("kitchen")
	vendor.Sources[0].Vendor = "Acme Inc"
	for name, tc := range map[string]struct {
		skills config.SkillsConfig
		data   string
		want   string
	}{
		"a bad name":                          {skills: named("My Kitchen"), want: `"My Kitchen" isn't 1 to 64 letters`},
		"no name":                             {skills: named(""), want: `"" isn't 1 to 64 letters`},
		"a repeated name":                     {skills: named("kitchen", "kitchen"), want: `two sources are named "kitchen"`},
		"the lab's own name":                  {skills: named("harness-lab"), want: `two sources are named "harness-lab"`},
		"a bad vendor":                        {skills: vendor, want: `the vendor of source "kitchen": "Acme Inc" isn't`},
		"a cache in the data directory":       {skills: config.SkillsConfig{Cache: filepath.Join(home, "data", "skills")}, data: filepath.Join(home, "data"), want: "set skills.cache"},
		"a cache that holds it":               {skills: config.SkillsConfig{Cache: home}, data: filepath.Join(home, "data"), want: "set skills.cache"},
		"a cache in it through a link":        {skills: config.SkillsConfig{Cache: filepath.Join(link, "data", "skills")}, data: filepath.Join(home, "data"), want: "set skills.cache"},
		"a cache among the sessions":          {skills: config.SkillsConfig{Cache: filepath.Join(home, "agent", "skills")}, want: "set skills.cache"},
		"a cache where credentials are":       {skills: config.SkillsConfig{Cache: filepath.Join(home, ".ssh", "skills")}, want: "set skills.cache"},
		"the user's cache, with the data too": {data: filepath.Join(home, ".cache", "harness-lab"), want: "set skills.cache"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", home)
			cfg := configtest.Config(t)
			cfg.Skills = tc.skills
			if tc.data != "" {
				cfg.Data.Dir = tc.data
			}
			var log, stderr syncBuffer
			if code := app.New(cfg, &log).Run(t.Context(), &stderr); code != 1 {
				t.Errorf("Run = %d, want 1", code)
			}
			if got := stderr.String(); !strings.HasPrefix(got, "service failed: ") || !strings.Contains(got, "skills") || !strings.Contains(got, tc.want) {
				t.Errorf("stderr = %q, want a failure of the skills that says %q", got, tc.want)
			}
		})
	}
}

func TestSkills_ASessionStoredBeforeThemOpensAndAnswers(t *testing.T) {
	const id = "01a27ab8-c310-7551-82c4-d39bbb35c66e"
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{"Load it": {loading(t, artifactPage)}}))
	if err := os.CopyFS(cfg.Data.Dir, os.DirFS(filepath.Join("testdata", "before-skills"))); err != nil {
		t.Fatal(err)
	}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	want := []string{"user: Write it", "assistant: Written."}
	if got := readThread(t, addr, id); !slices.Equal(messages(got.Items), want) || !slices.Equal(outcomesOf(got.Items), []string{chat.Ran}) || got.Session.State != chat.Done {
		t.Fatalf("the stored session is %s with %q and %q, want it done with %q and its call Ran", got.Session.State, messages(got.Items), outcomesOf(got.Items), want)
	}
	answered(t, follow(t, addr, ""), addr, id, "Load it")
	if got := readThread(t, addr, id); !slices.Equal(messages(got.Items), append(want, "user: Load it", "assistant: Done.")) || !slices.Equal(outcomesOf(got.Items), []string{chat.Ran, chat.Ran}) {
		t.Errorf("after an answer the session holds %q and %q, want the new message, its load, and its reply too", messages(got.Items), outcomesOf(got.Items))
	}
}

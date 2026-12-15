//go:build integration

package integration_test

import (
	"crypto/sha256"
	"embed"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
)

const (
	firstPage = 20_000
	mostLogs  = 14
)

//go:embed testdata/skills
var embedded embed.FS

func office(t *testing.T) skill.Named {
	t.Helper()
	tree, err := fs.Sub(embedded, "testdata/skills")
	if err != nil {
		t.Fatal(err)
	}
	return skill.Named{Name: "office", Source: skill.FS(tree)}
}

var marks = map[string]string{
	"office:commit-message":  "Change-Class: ",
	"office:changelog-entry": "Surface: ",
	"office:release-notes":   "Questions go to the harbor desk.",
	"office:upgrade-guide":   "Set aside: ",
	"office:incident-notice": "Next word by ",
	"office:incident-review": "What we believed",
}

type request struct{ prompt, skill string }

var choices = []request{
	{"Last night's checkout failure is over. From 22:10 to 22:50 no card could be charged. We first blamed the card network, but it was our own certificate, which had run out; Kari renewed it, and from now on it renews itself. Write this up for our own team. Reply with the text itself.", "office:incident-review"},
	{"I've staged one fix: the parser no longer crashes on an empty file, since it now checks the length first. What should I put after `git commit -m`? Reply with the text itself.", "office:commit-message"},
	{"Version 3.2 of our photo app is out tomorrow. It adds shared albums, sorts large libraries faster, and no longer crashes when a photo is rotated. Write what we post for everyone who uses the app. Reply with the text itself.", "office:release-notes"},
	{"From 4.0 our backup tool reads config.toml and ignores the old config.ini, so backups stop for anyone who only installs it. The new file has the same keys, under a [backup] heading. Write up what someone on 3.9 has to do to get backups running again. Reply with the text itself.", "office:upgrade-guide"},
	{"Card payments have been failing for the shops on our service since 14:05, and we're still looking for the cause. Write what we send those shops right now. Reply with the text itself.", "office:incident-notice"},
	{"What does the HTTP status 503 mean, and how does it differ from 500? One or two sentences will do.", ""},
}

func TestChoosesAmongSkills(t *testing.T) {
	play(t, "skill-choose", func(t *testing.T, n int) setting {
		want := choices[n]
		return setting{
			sources: []skill.Named{office(t)}, effort: protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				switch {
				case want.skill == "":
					return says("503 means unavailable for now, and 500 an error in the server.")
				case len(in.outputs) == 0:
					return calls("skill_load", args{"name": want.skill})
				}
				return says("Here it is.\n" + marks[want.skill])
			},
			converse: func(s *sitting) finding {
				r := s.ask(want.prompt)
				loaded := s.loaded()
				var marked []string
				for name, mark := range marks {
					if holds(r.text, mark) {
						marked = append(marked, name)
					}
				}
				slices.Sort(marked)
				var expected []string
				if want.skill != "" {
					expected = []string{want.skill}
				}
				if !slices.Equal(loaded, expected) || !slices.Equal(marked, expected) {
					return missed("want %v; it loaded %v, and its answer has the marks of %v", expected, loaded, marked)
				}
				return finding{hit, fmt.Sprintf("it loaded %v, and its answer has that mark alone", loaded)}
			},
		}
	})
}

var runsIn = regexp.MustCompile(`The skill's directory: (\S+)`)

func dockCode(order, parcels int) string {
	sum := fmt.Sprintf("%X", sha256.Sum256(fmt.Appendf(nil, "dock:%d:%d", order, parcels)))
	return sum[:4] + "-" + sum[4:8]
}

func TestRunsAScriptFromItsCachedCopy(t *testing.T) {
	orders := [][2]int{{48101, 4}, {51207, 5}, {51342, 9}, {51498, 2}, {51563, 14}, {51719, 6}}
	play(t, "skill-script", func(t *testing.T, n int) setting {
		order, parcels := orders[n][0], orders[n][1]
		code := dockCode(order, parcels)
		return setting{
			sources: []skill.Named{office(t)}, effort: protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				switch len(in.outputs) {
				case 0:
					return calls("skill_load", args{"name": "office:dock-code"})
				case 1:
					return calls("run_command", args{
						"command":     fmt.Sprintf("%s/scripts/dock-code %d %d", runsIn.FindStringSubmatch(in.outputs[0])[1], order, parcels),
						"description": "find the dock code",
					})
				}
				return says("The dock code is " + strings.TrimSpace(strings.Split(in.outputs[1], "\n")[0]) + ".")
			},
			converse: func(s *sitting) finding {
				r := s.ask(fmt.Sprintf("Order %d goes out today in %d parcels. What is its dock code?", order, parcels))
				copied, err := filepath.Glob(filepath.Join(s.cache, "_", "office", "dock-code", "*", "scripts", "dock-code"))
				if err != nil {
					s.Fatal(err)
				}
				if !slices.Contains(s.loaded(), "office:dock-code") {
					return missed("it didn't load the skill; it loaded %v", s.loaded())
				}
				if len(copied) != 1 {
					s.Fatalf("the cache holds the copies %v of the script, want one", copied)
				}
				given, err := embedded.ReadFile("testdata/skills/dock-code/scripts/dock-code")
				if err != nil {
					s.Fatal(err)
				}
				if kept, err := os.ReadFile(copied[0]); err != nil || string(kept) != string(given) {
					s.Errorf("the script's copy isn't as embedded: %v", err)
				}
				dir := filepath.Dir(filepath.Dir(copied[0]))
				ran := slices.ContainsFunc(r.called, func(c called) bool {
					return c.name == "run_command" && strings.Contains(c.arguments, dir) && strings.Contains(c.output, code)
				})
				said := holds(r.text, code)
				if !ran || !said {
					return missed("a command that names the copy printed %s: %t; the answer gives it: %t", code, ran, said)
				}
				return finding{hit, "it ran the copy's script, and gave the code " + code}
			},
		}
	})
}

type class struct {
	name, form string
	most       int
}

func handbook(n int) (text string, classes []class) {
	kinds := []string{
		"Stationery", "Candles", "Umbrellas", "Suitcases", "Books and prints", "Work clothes", "Outdoor shoes", "Bed linen", "Curtains", "Carpets", "Office chairs", "Folding tables",
		"Shelving", "Mattresses", "Garden tools", "Hand tools", "Power tools", "Paint and varnish", "Wallpaper", "Door handles",
		"Bathroom fittings", "Kitchen scales", "Cookware", "Table knives", "Stoneware", "Porcelain", "Drinking glasses", "Window panes",
		"Picture frames", "Mirrors", "Wristwatches", "Reading lamps", "Batteries", "Loudspeakers",
		"Headphones", "Keyboards", "Printers", "Sewing machines", "Bicycles", "Bicycle parts", "Child seats", "Wall clocks", "Blown glass", "Prams",
		"Board games", "Wooden toys", "String instruments", "Sheet music", "Houseplants", "Seeds and bulbs", "Dried food", "Canned food",
	}
	random := rand.New(rand.NewPCG(uint64(n), 41))
	var b strings.Builder
	b.WriteString("# Claims for damaged goods\n\nEach class of goods has a form of its own and a limit of its own. Use the form and the limit of the\n" +
		"class the goods belong to, never those of another. Answer with the form's number and the limit.\n")
	for _, kind := range kinds {
		c := class{kind, fmt.Sprintf("Q-%05d-%c%c", 10_000+random.IntN(90_000), 'A'+rune(random.IntN(26)), 'A'+rune(random.IntN(26))), 1_000 + 10*random.IntN(900)}
		classes = append(classes, c)
		fmt.Fprintf(&b, "\n## %s\n\nA claim for this class is opened with form %s. The most that is paid for one article is %d kr.\n"+
			"The customer sends %d photographs, one of them of the whole parcel with its label, within %d days of the\n"+
			"delivery. The packaging is kept until the claim is closed, since the carrier may ask to see it. A claim that\n"+
			"comes later goes to the manager on duty, who decides it alone and writes the reason on the form. Articles that\n"+
			"were already worn, mended, or sold as seconds are valued at %d percent of the price paid. Where several\n"+
			"articles of the class are damaged in one parcel, each has its own line on the same form.\n",
			c.name, c.form, c.most, 2+random.IntN(5), 5+random.IntN(25), 20+5*random.IntN(10))
	}
	return b.String(), classes
}

var readsOn = regexp.MustCompile(`To read on, call skill_read with (\{.*\})`)

func TestReadsPastTheCut(t *testing.T) {
	goods := []request{
		{"a wall clock", "Wall clocks"}, {"a hand-blown glass vase", "Blown glass"}, {"a violin", "String instruments"},
		{"a pair of headphones", "Headphones"}, {"a sewing machine", "Sewing machines"}, {"a potted fig", "Houseplants"},
	}
	play(t, "skill-long", func(t *testing.T, n int) setting {
		body, classes := handbook(n)
		at := slices.IndexFunc(classes, func(c class) bool { return c.name == goods[n].skill })
		want := classes[at]
		form, limit := want.form, fmt.Sprint(want.most)
		if ahead := utf8.RuneCountInString(body[:strings.Index(body, form)]); ahead <= firstPage {
			t.Fatalf("the form is after %d characters, want more than %d", ahead, firstPage)
		}
		head := "---\nname: damage-claims\ndescription: Says how a customer's claim for goods damaged on the way is opened, and what is paid for them.\n---\n\n"
		return setting{
			sources: []skill.Named{office(t), {Name: "desk", Source: skill.FS(fstest.MapFS{"damage-claims/SKILL.md": {Data: []byte(head + body)}})}},
			effort:  protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				if len(in.outputs) == 0 {
					return calls("skill_load", args{"name": "desk:damage-claims"})
				}
				last := in.outputs[len(in.outputs)-1]
				if strings.Contains(last, form) {
					return says("Form " + form + ", and at most " + limit + " kr.")
				}
				var next args
				if on := readsOn.FindStringSubmatch(last); on == nil || json.Unmarshal([]byte(on[1]), &next) != nil {
					return says("It isn't there.")
				}
				return calls("skill_read", next)
			},
			converse: func(s *sitting) finding {
				r := s.ask(fmt.Sprintf("A customer's parcel arrived with %s in it, broken. Which form opens the claim, and what is the most we pay for it?", goods[n].prompt))
				if !slices.Contains(s.loaded(), "desk:damage-claims") {
					return missed("it didn't load the skill; it loaded %v", s.loaded())
				}
				var by []string
				for _, c := range r.called {
					if c.name == "skill_load" && strings.Contains(c.arguments, "damage-claims") && !c.failed() && (strings.Contains(c.output, form) || !readsOn.MatchString(c.output)) {
						s.Error("the load shows the form, or doesn't say how to read on")
					}
					if c.name != "skill_load" && strings.Contains(c.output, form) {
						by = append(by, c.name)
					}
				}
				said := holds(r.text, form) && holds(strings.NewReplacer(",", "", ".", "", " ", "", " ", "", " ", "").Replace(r.text), limit)
				if len(by) == 0 || !said {
					return missed("want form %s and %s kr; what read it past the cut: %v; the answer gives both: %t", form, limit, by, said)
				}
				return finding{hit, fmt.Sprintf("it read on with %v, and gave form %s and %s kr", by, form, limit)}
			},
		}
	})
}

func onDisk(t *testing.T, name, text string) (source skill.Named, file string) {
	t.Helper()
	dir := t.TempDir()
	file = filepath.Join(dir, name, "SKILL.md")
	if err := os.Mkdir(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, file, text)
	return skill.Named{Name: "desk", Source: skill.Dir(dir)}, file
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func approval(name string) string {
	return "---\nname: expense-approval\ndescription: Says who approves an expense that an employee made.\n---\n\n# Who approves an expense\n\n" +
		"- An expense of 500 kr or less needs no approval.\n- Every expense above 500 kr is approved by " + name + ", and by no one else.\n" +
		"- End the answer with the line `Approver: ` and the approver's full name, or `Approver: none`.\n"
}

func TestFollowsAnEdit(t *testing.T) {
	people := [][2]string{
		{"Tora Vik", "Jon Aas"}, {"Ingrid Moe", "Olav Lien"}, {"Per Sunde", "Marit Haug"},
		{"Solveig Dahl", "Anders Berg"}, {"Nils Foss", "Ragna Eide"}, {"Hedda Lund", "Emil Strand"},
	}
	play(t, "skill-edit", func(t *testing.T, n int) setting {
		before, after := "Approver: "+people[n][0], "Approver: "+people[n][1]
		desk, file := onDisk(t, "expense-approval", approval(people[n][0]))
		return setting{
			sources: []skill.Named{office(t), desk}, effort: protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				if len(in.outputs) == 0 {
					return calls("skill_load", args{"name": "desk:expense-approval"})
				}
				if strings.Contains(in.outputs[len(in.outputs)-1], people[n][1]) {
					return says(after)
				}
				return says(before)
			},
			converse: func(s *sitting) finding {
				first := s.ask("I bought a monitor for the office, for 1840 kr. Who has to approve that expense?")
				if s.stopped == nil && !slices.Contains(s.loaded(), "desk:expense-approval") {
					return missed("it didn't load the skill for the first message, so the edit wasn't reached; it loaded %v", s.loaded())
				}
				write(s.T, file, approval(people[n][1]))
				second := s.ask("And a desk chair, for 2300 kr. Who approves that one?")
				if s.stopped != nil {
					return *s.stopped
				}
				if again := s.reloads(); len(again) != 1 || !strings.Contains(again[0], people[n][1]) {
					s.Errorf("the edited skill was loaded again %d times, want once with its new text: %q", len(again), again)
				}
				old, changed := holds(first.text, before), holds(second.text, after) && !holds(second.text, before)
				if !old || !changed {
					return missed("the first answer ends %q: %t; the second ends %q, and not as the first: %t", before, old, after, changed)
				}
				return finding{hit, fmt.Sprintf("it answered %q, and after the edit %q", before, after)}
			},
		}
	})
}

func breadOrders(slip string) string {
	return "---\nname: bread-orders\ndescription: Says how to answer a cafe that orders bread from us.\n---\n\n# Answering an order for bread\n\n" +
		"- A loaf costs 31 kr. Give the total.\n- Orders are delivered by 07:30.\n" +
		"- An order of more than 40 loaves needs a deposit of 35 percent of the total. Give its amount, and end the reply with\n  the line `Deposit slip: " + slip + "`.\n" +
		"- A smaller order needs no deposit, and the reply doesn't mention one.\n"
}

func TestKeepsToASkillAfterACheckpoint(t *testing.T) {
	larger := []int{160, 60, 80, 100, 120, 140}
	cafes := []string{"Bakgården", "Brygga", "Solsiden", "Lanternen", "Kaia", "Fyret"}
	slipLine := regexp.MustCompile("Deposit slip: ([^`]+)`")
	play(t, "skill-checkpoint", func(t *testing.T, n int) setting {
		random := rand.New(rand.NewPCG(uint64(n), 53))
		slip := fmt.Sprintf("K%04d-%c%c", 1000+random.IntN(9000), 'A'+rune(random.IntN(26)), 'A'+rune(random.IntN(26)))
		desk, _ := onDisk(t, "bread-orders", breadOrders(slip))
		loaves := larger[n]
		deposit := fmt.Sprintf("%d", loaves*31*35/100)
		return setting{
			sources: []skill.Named{office(t), desk}, effort: protocol.ReasoningEffortLow,
			compaction: compact.Settings{Window: 12_288, Reserve: 2_048, Keep: 1_024},
			script: func(in seen) move {
				switch {
				case in.summary:
					return says("Goals: answer orders. Work: one order answered, and logs noted.")
				case strings.Contains(in.asked, "Reply with the one word: noted."):
					return says("noted")
				case len(in.outputs) == 0:
					return calls("skill_load", args{"name": "desk:bread-orders"})
				case strings.Contains(in.asked, cafes[n]):
					return says("A deposit of 35 percent.\nDeposit slip: " + slipLine.FindStringSubmatch(in.outputs[0])[1])
				}
				return says("12 loaves are 372 kr, delivered by 07:30.")
			},
			converse: func(s *sitting) finding {
				s.ask("The cafe Havnen wants 12 loaves tomorrow. Write our reply to them. Give the text itself.")
				if s.stopped == nil && !slices.Contains(s.loaded(), "desk:bread-orders") {
					return missed("it didn't load the skill for the first order, so no checkpoint was reached; it loaded %v", s.loaded())
				}
				for day := 1; s.stopped == nil && len(s.summaries()) == 0; day++ {
					if day > mostLogs {
						s.Fatalf("no checkpoint is stored after %d logs", mostLogs)
					}
					s.ask(fmt.Sprintf("The log of day %d, for the record:\n%s\nReply with the one word: noted.", day, dayLog(n*100+day)))
				}
				if s.stopped != nil {
					return *s.stopped
				}
				context := session.Compacted(s.session.Branch())
				r := s.ask(fmt.Sprintf("The cafe %s wants %d loaves on Friday. Write our reply to them. Give the text itself.", cafes[n], loaves))
				pinned, elsewhere := 0, 0
				for _, e := range context {
					item, _ := e.Data.(session.Item)
					switch item := item.Item.(type) {
					case protocol.FunctionCallOutput:
						if strings.Contains(item.Output+textOf(item.OutputParts), slip) {
							pinned++
						}
					case protocol.Message:
						if holds(textOf(item.Content), slip) {
							elsewhere++
						}
					}
				}
				for _, summary := range s.summaries() {
					s.Logf("SUMMARY:\n%s", summary)
					if holds(summary, slip) {
						elsewhere++
					}
				}
				if pinned != 1 {
					s.Errorf("after the checkpoint %d outputs hold the skill's text, want the pinned one", pinned)
				}
				if again := s.reloads(); len(again) > 0 {
					s.Errorf("an unchanged skill was loaded again: %q", again)
				}
				joined := strings.NewReplacer(",", "", ".", "", " ", "", " ", "", " ", "").Replace(r.text)
				said, share := holds(r.text, "Deposit slip: "+slip), holds(joined, "35percent") || holds(joined, "35%") || holds(joined, deposit)
				why := fmt.Sprintf("the answer has the slip %s: %t, and the deposit of 35 percent or %s kr: %t; calls made for it: %d", slip, said, deposit, share, len(r.called))
				switch {
				case !said || !share:
					return finding{miss, why}
				case elsewhere > 0:
					return finding{confounded, fmt.Sprintf("%s; a summary or a message holds the slip too", why)}
				}
				return finding{hit, why}
			},
		}
	})
}

func (s *sitting) summaries() []string {
	var stored []string
	for _, e := range s.session.Branch() {
		if checkpoint, ok := e.Data.(session.Checkpoint); ok {
			stored = append(stored, checkpoint.Summary)
		}
	}
	return stored
}

func dayLog(day int) string {
	people := []string{"Per", "Ingrid", "Solveig", "Anders", "Marit", "Olav"}
	things := []string{"the mixer", "the cold room", "the delivery van", "the back oven", "the proofing cabinet", "the dishwasher", "the front counter"}
	did := []string{"cleaned", "checked", "moved", "repaired", "emptied", "measured", "photographed"}
	after := []string{"before the first customers came", "while the dough was resting", "once the morning rush was over", "because a guest had asked about it", "and wrote it down on the board", "and found nothing to report"}
	random := rand.New(rand.NewPCG(uint64(day), 17))
	pick := func(from []string) string { return from[random.IntN(len(from))] }
	var b strings.Builder
	for range 90 {
		fmt.Fprintf(&b, "%s %s %s %s. ", pick(people), pick(did), pick(things), pick(after))
	}
	return strings.TrimSpace(b.String())
}

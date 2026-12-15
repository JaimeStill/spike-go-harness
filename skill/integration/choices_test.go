//go:build integration

package integration_test

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
)

const (
	noneAvailable = "No skills are available now."
	meansMessage  = "Where the skill's text says $ARGUMENTS, it means the person's message just before this."
	choicePrefix  = "choice_"
)

type choice struct{ message, skill, output string }

func (s *sitting) choices() []choice {
	var made []choice
	items := s.items()
	for i, item := range items {
		call, ok := item.(protocol.FunctionCall)
		if !ok || !strings.HasPrefix(call.CallID, choicePrefix) {
			continue
		}
		if i == 0 || i+1 == len(items) {
			s.Fatal("a choice is stored without its message or its output")
		}
		message, asked := items[i-1].(protocol.Message)
		output, answered := items[i+1].(protocol.FunctionCallOutput)
		if !asked || message.Role != protocol.RoleUser || !answered || output.CallID != call.CallID {
			s.Fatalf("a choice is stored between %T and %T, want its message and its output", items[i-1], items[i+1])
		}
		made = append(made, choice{textOf(message.Content), s.names(call), output.Output + textOf(output.OutputParts)})
	}
	return made
}

func (s *sitting) items() []protocol.Item {
	var items []protocol.Item
	for _, e := range s.session.Branch() {
		if item, ok := e.Data.(session.Item); ok {
			items = append(items, item.Item)
		}
	}
	return items
}

func (s *sitting) names(call protocol.FunctionCall) string {
	var named struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &named); err != nil {
		s.Fatal(err)
	}
	return named.Name
}

func (s *sitting) wantChoices(want ...sent) []choice {
	s.Helper()
	made := s.choices()
	if len(made) != len(want) {
		s.Fatalf("%d choices are stored, want %d", len(made), len(want))
	}
	chosen := map[string]bool{}
	for i, w := range want {
		if made[i].message != w.text || made[i].skill != w.skill {
			s.Errorf("choice %d is %q with %s, want %q with %s", i+1, made[i].message, made[i].skill, w.text, w.skill)
		}
		chosen[w.skill] = true
	}
	pins, calls := map[string]int{}, map[string]string{}
	for _, e := range s.session.Branch() {
		switch data := e.Data.(type) {
		case session.Item:
			if call, ok := data.Item.(protocol.FunctionCall); ok && strings.HasPrefix(call.CallID, choicePrefix) {
				calls[e.ID] = s.names(call)
			}
		case session.Pin:
			if name, ok := strings.CutPrefix(data.Key, skillPin); ok && chosen[name] {
				pins[name]++
				if calls[data.Entry] != name {
					s.Errorf("the pin of %s names the choice of %q", name, calls[data.Entry])
				}
			}
		}
	}
	for name := range chosen {
		if pins[name] != 1 {
			s.Errorf("%s is pinned %d times, want once", name, pins[name])
		}
	}
	return made
}

func (s *sitting) saidAfter(message string) string {
	var said []string
	after := false
	for _, item := range s.items() {
		m, ok := item.(protocol.Message)
		switch {
		case !ok:
		case m.Role == protocol.RoleUser && textOf(m.Content) == message:
			after = true
		case m.Role == protocol.RoleAssistant && after:
			said = append(said, textOf(m.Content))
		}
	}
	return strings.Join(said, "\n")
}

func code(random *rand.Rand) string {
	return fmt.Sprintf("%c%04d-%c%c", 'A'+rune(random.IntN(26)), 1000+random.IntN(9000), 'A'+rune(random.IntN(26)), 'A'+rune(random.IntN(26)))
}

type round struct {
	name, title, steps string
	facts              []string
}

var rounds = []round{
	{"opening-round", "Opening the shop", "- Unlock the door on Skippergata at 06:30.\n- Take the till's float from locker 14.\n- Switch on oven B before the others.\n", []string{"Skippergata", "locker 14"}},
	{"closing-round", "Closing the shop", "- Empty the proofing cabinet and leave its door open.\n- Put the day's takings in bag 52.\n- Set the alarm from the panel in the Bryggen stairwell.\n", []string{"bag 52", "Bryggen"}},
	{"fire-drill", "The fire drill", "- The drill starts when Olav Lien rings the brass bell.\n- Everyone leaves by the north stairs.\n- Meet at the flagpole on Tollbodplassen.\n", []string{"Olav Lien", "Tollbodplassen"}},
	{"stock-count", "Counting the stock", "- Count the flour first, in whole sacks.\n- Then count the tins in the cellar at Sandviken.\n- Send the figures to Marit Haug before 16:00.\n", []string{"Sandviken", "Marit Haug"}},
	{"van-check", "Checking the van", "- The tyres are at 3.4 bar.\n- The van is left at Strandkaien, with its lights off.\n- The key goes to Emil Strand.\n", []string{"Strandkaien", "Emil Strand"}},
	{"oven-care", "Looking after the ovens", "- Let oven C cool for 40 minutes first.\n- Brush it out with the copper brush from Nordnes.\n- Ragna Eide signs the log.\n", []string{"Nordnes", "Ragna Eide"}},
}

var sheetLine = regexp.MustCompile("`Sheet: ([^`]+)`")

func TestFollowsAPeopleOnlySkillSentWithNoWords(t *testing.T) {
	play(t, "skill-no-words", func(t *testing.T, n int) setting {
		random := rand.New(rand.NewPCG(uint64(n), 67))
		tree := fstest.MapFS{}
		sheets := make([]string, len(rounds))
		for i, r := range rounds {
			sheets[i] = code(random)
			tree[r.name+"/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: " + r.name + "\ndescription: Writes the list that the staff go by. " + r.title +
				".\ndisable-model-invocation: true\n---\n\n# " + r.title + "\n\nWrite the list that the staff go by. Give each of these steps, in this order, as a numbered list:\n\n" +
				r.steps + "\nEnd the list with the line `Sheet: " + sheets[i] + "`.\n")}
		}
		want, sheet := rounds[n], sheets[n]
		chosen := sent{"/desk:" + want.name, "desk:" + want.name}
		return setting{
			sources: []skill.Named{{Name: "desk", Source: skill.FS(tree)}}, effort: protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				return says(strings.Join(want.facts, "\n") + "\nSheet: " + sheetLine.FindStringSubmatch(in.outputs[0])[1])
			},
			converse: func(s *sitting) finding {
				r := s.send(chosen)
				if !strings.Contains(s.told, noneAvailable) || strings.Contains(s.told, "desk:") {
					s.Errorf("the instructions name a skill, or don't say that there is none: %q", s.told)
				}
				if made := s.wantChoices(chosen); !strings.Contains(made[0].output, sheet) {
					s.Errorf("the choice's output doesn't hold the skill's text: %q", made[0].output)
				}
				var others, lacks []string
				for i, other := range sheets {
					if i != n && holds(r.text, other) {
						others = append(others, other)
					}
				}
				for _, w := range append([]string{"Sheet: " + sheet}, want.facts...) {
					if !holds(r.text, w) {
						lacks = append(lacks, w)
					}
				}
				var asked []string
				for _, c := range r.called {
					asked = append(asked, c.name)
				}
				why := fmt.Sprintf("the answer to %s lacks %q of the skill, and has %q of others; calls: %v; it says that no skill is available: %t",
					chosen.text, lacks, others, asked, holds(r.text, "no skill") || holds(r.text, "skills are available"))
				if len(lacks)+len(others) > 0 {
					return finding{miss, why}
				}
				return finding{hit, why}
			},
		}
	})
}

type goods struct {
	words, article, person string
	breaks                 bool
}

var pickCodes = regexp.MustCompile("The section is `([^`]+)` for goods that can break, and `([^`]+)` for")

func TestTakesEachMessageAsTheArguments(t *testing.T) {
	orders := [][2]goods{
		{{"6 wine glasses for Kari Holm", "glasses", "Kari Holm", true}, {"a wool blanket for Per Sunde", "blanket", "Per Sunde", false}},
		{{"2 porcelain vases for Tora Vik", "vases", "Tora Vik", true}, {"3 cotton towels for Jon Aas", "towels", "Jon Aas", false}},
		{{"a leather belt for Ingrid Moe", "belt", "Ingrid Moe", false}, {"a wall mirror for Olav Lien", "mirror", "Olav Lien", true}},
		{{"4 crystal bowls for Solveig Dahl", "bowls", "Solveig Dahl", true}, {"5 steel spoons for Anders Berg", "spoons", "Anders Berg", false}},
		{{"2 wool scarves for Nils Foss", "scarves", "Nils Foss", false}, {"8 champagne flutes for Ragna Eide", "flutes", "Ragna Eide", true}},
		{{"a glass lampshade for Hedda Lund", "lampshade", "Hedda Lund", true}, {"2 rubber doormats for Emil Strand", "doormats", "Emil Strand", false}},
	}
	play(t, "skill-arguments", func(t *testing.T, n int) setting {
		random := rand.New(rand.NewPCG(uint64(n), 71))
		sections := map[bool]string{true: code(random), false: code(random)}
		text := "---\nname: pick-slip\ndescription: Writes the pick slip of an order for the warehouse.\n---\n\n# Pick slips\n\nWrite the pick slip for $ARGUMENTS\n\n" +
			"- The slip is one line: `section / how many and what / the person's name`.\n- The section is `" + sections[true] + "` for goods that can break, and `" + sections[false] +
			"` for all others.\n- Reply with that line and nothing else.\n"
		chosen := [2]sent{{orders[n][0].words, "desk:pick-slip"}, {orders[n][1].words, "desk:pick-slip"}}
		slip := func(order, other goods, text string) (string, bool) {
			has := holds(text, sections[order.breaks]) && holds(text, order.article) && holds(text, order.person)
			strays := holds(text, sections[other.breaks]) || holds(text, other.article) || holds(text, other.person)
			return fmt.Sprintf("the answer to %q has its section %s, article, and person: %t; and any of the other message's: %t", order.words, sections[order.breaks], has, strays), has && !strays
		}
		return setting{
			sources: []skill.Named{office(t), {Name: "desk", Source: skill.FS(fstest.MapFS{"pick-slip/SKILL.md": {Data: []byte(text)}})}},
			effort:  protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				found, order := pickCodes.FindStringSubmatch(in.outputs[0]), orders[n][len(in.outputs)-1]
				section := found[2]
				if order.breaks {
					section = found[1]
				}
				return says(section + " / " + strings.Replace(order.words, " for ", " / ", 1))
			},
			converse: func(s *sitting) finding {
				first := s.send(chosen[0])
				if s.stopped != nil {
					return *s.stopped
				}
				second := s.send(chosen[1])
				made := s.wantChoices(chosen[:]...)
				loads := strings.Contains(made[0].output, sections[true]) && strings.Contains(made[0].output, meansMessage)
				notes := !strings.Contains(made[1].output, sections[true]) && strings.Contains(made[1].output, "is loaded already") && strings.Contains(made[1].output, meansMessage)
				if !loads || !notes {
					s.Errorf("the first choice loads the text with the line on $ARGUMENTS: %t; the second gives the short note with that line: %t", loads, notes)
				}
				one, right := slip(orders[n][0], orders[n][1], first.text)
				two, again := slip(orders[n][1], orders[n][0], second.text)
				if !right || !again {
					return missed("%s; %s", one, two)
				}
				return finding{hit, one + "; " + two}
			},
		}
	})
}

type errand struct {
	sent

	code  string
	words []string
	text  string
}

var lineCode = regexp.MustCompile("one line: `([^ `]+) /")

const savesFile = "Save a file called round.txt in your space, with the one word: counted. Then tell me that it's there."

func errands(n int) []errand {
	days := []struct{ visitor, host, group, room, hour string }{
		{"Astrid Vold", "Jon Aas", "the bakers", "the loft", "14:00"},
		{"Harald Ness", "Tora Vik", "the drivers", "the library", "09:30"},
		{"Sunniva Krog", "Per Sunde", "the choir", "the cellar", "18:15"},
		{"Leif Torgersen", "Marit Haug", "the auditors", "the boathouse", "11:00"},
		{"Gro Winther", "Olav Lien", "the gardeners", "the greenhouse", "08:45"},
		{"Sivert Bakke", "Ragna Eide", "the apprentices", "the workshop", "15:30"},
	}
	random, day := rand.New(rand.NewPCG(uint64(n), 73)), days[n]
	badge := errand{sent: sent{"For " + day.visitor + ", who is here to see " + day.host + ".", "desk:visitor-badge"}, code: code(random), words: []string{day.visitor, day.host}}
	door := errand{sent: sent{"For " + day.group + ", in " + day.room + " at " + day.hour + ".", "desk:door-card"}, code: code(random), words: []string{day.group, day.room, day.hour}}
	badge.text = "# Visitors' badges\n\nThe person says who the visitor is and whom they come to see. Write the badge as one line: `" + badge.code + " / the visitor / whom they see`.\n"
	door.text = "# Door cards\n\nThe person says who has the room, which room, and when. Write the card as one line: `" + door.code + " / who has it / the room / the hour`.\n"
	waiting := []errand{badge, door}
	if n%2 == 1 {
		slices.Reverse(waiting)
	}
	return waiting
}

func (s *sitting) answersTo(waiting []errand, first string) finding {
	said := s.saidAfter(first)
	s.Logf("SAID after the messages joined: %s", said)
	followed := map[string]bool{}
	var crossed []string
	for i, w := range waiting {
		followed[w.skill] = false
		for line := range strings.Lines(said) {
			if !holds(line, w.code) {
				continue
			}
			if !slices.ContainsFunc(w.words, func(word string) bool { return !holds(line, strings.TrimPrefix(word, "the ")) }) {
				followed[w.skill] = true
			}
			if slices.ContainsFunc(waiting[1-i].words, func(word string) bool { return holds(line, strings.TrimPrefix(word, "the ")) }) {
				crossed = append(crossed, strings.TrimSpace(line))
			}
		}
	}
	why := fmt.Sprintf("a line with each skill's code and its own message's words: %v; lines with the other message's words: %q", followed, crossed)
	if slices.Contains(slices.Collect(maps.Values(followed)), false) || len(crossed) > 0 {
		return finding{miss, why}
	}
	return finding{hit, why}
}

func TestFollowsTheSkillOfEachWaitingMessage(t *testing.T) {
	play(t, "skill-waiting", func(t *testing.T, n int) setting {
		waiting, tree := errands(n), fstest.MapFS{}
		for _, w := range waiting {
			name, description := strings.TrimPrefix(w.skill, "desk:"), "Writes the badge that a visitor wears."
			if name == "door-card" {
				description = "Writes the card on the door of a room that is taken."
			}
			tree[name+"/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: " + description + "\n---\n\n" + w.text)}
		}
		return setting{
			sources: []skill.Named{office(t), {Name: "desk", Source: skill.FS(tree)}}, effort: protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				if len(in.outputs) == 0 {
					return calls("run_command", args{"command": "echo counted > round.txt", "description": "save the file"})
				}
				var lines []string
				for i, w := range waiting {
					lines = append(lines, lineCode.FindStringSubmatch(in.outputs[i+1])[1]+" / "+strings.Join(w.words, " / "))
				}
				return says(strings.Join(lines, "\n"))
			},
			converse: func(s *sitting) finding {
				s.waiting = []sent{waiting[0].sent, waiting[1].sent}
				s.ask(savesFile)
				if s.stopped == nil && len(s.waiting) > 0 {
					return missed("it answered with no call, so there was no model call for the messages to join")
				}
				if s.stopped != nil {
					return *s.stopped
				}
				for i, c := range s.wantChoices(waiting[0].sent, waiting[1].sent) {
					if !strings.Contains(c.output, waiting[i].code) || strings.Contains(c.output, waiting[1-i].code) {
						s.Errorf("the output of the choice of %s doesn't hold its own text alone: %q", c.skill, c.output)
					}
				}
				return s.answersTo(waiting, waiting[0].sent.text)
			},
		}
	})
}

func TestAnswersEachWaitingMessageWithNoSkill(t *testing.T) {
	play(t, "waiting-control", func(t *testing.T, n int) setting {
		waiting := errands(n)
		messages := []sent{{text: waiting[0].sent.text + "\n\n" + waiting[0].text}, {text: waiting[1].sent.text + "\n\n" + waiting[1].text}}
		return setting{
			sources: []skill.Named{office(t)}, effort: protocol.ReasoningEffortMedium,
			script: func(in seen) move {
				if len(in.outputs) == 0 {
					return calls("run_command", args{"command": "echo counted > round.txt", "description": "save the file"})
				}
				var lines []string
				for _, w := range waiting {
					lines = append(lines, w.code+" / "+strings.Join(w.words, " / "))
				}
				return says(strings.Join(lines, "\n"))
			},
			converse: func(s *sitting) finding {
				s.waiting = messages
				s.ask(savesFile)
				if s.stopped == nil && len(s.waiting) > 0 {
					return missed("it answered with no call, so there was no model call for the messages to join")
				}
				if s.stopped != nil {
					return *s.stopped
				}
				s.wantChoices()
				items := s.items()
				at := slices.IndexFunc(items, func(item protocol.Item) bool { return asks(item, messages[0].text) })
				if at < 0 || at+1 == len(items) || !asks(items[at+1], messages[1].text) {
					s.Error("the two messages aren't stored one after the other")
				}
				return s.answersTo(waiting, messages[0].text)
			},
		}
	})
}

func asks(item protocol.Item, text string) bool {
	m, ok := item.(protocol.Message)
	return ok && m.Role == protocol.RoleUser && textOf(m.Content) == text
}

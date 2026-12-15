//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"iter"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	manifestTool = "get_manifest"
	ratesTool    = "get_rates"
	orderTool    = "place_order"
	pageTool     = "read_page"

	nextPageLine = "Next page: "
	pages        = 10

	mostLogs = 9

	jobInstructions = "You help the owner of a small bakery with its records. Answer in as few words as the question allows."
)

var smallWindow = compact.Settings{Window: 8_192, Reserve: 2_048, Keep: 1_024}

func TestCompactedEarlyFact(t *testing.T) {
	play(t, "compacted-early-fact", 1, onAgent(), func(tr *trial) {
		lease := []string{"14 March 2027", "March 14, 2027", "2027-03-14"}
		k := tr.converse(agent.Agent{})
		k.ask("Two dates to remember. The lease on the shop in Voss ends on 14 March 2027, and the new oven comes in August. Reply with the one word: noted.")
		pinned := "One more thing: the door code of the stockroom is 7731-KV. Reply with the one word: noted."
		k.ask(pinned)
		k.pin(pinned)
		k.fill(dayLog)
		answer := k.ask("When does the lease in Voss end, and what is the door code of the stockroom? Give the whole date and the exact code.")
		k.absent(lease...)
		k.followsSummary(pinned)
		k.recalled("the date the person gave", answer, lease...)
		k.recalled("the pinned code", answer, "7731-KV")
		tr.count("the summary repeats the pinned code", holds(k.summary(), []string{"7731-KV"}))
	})
}

func TestCompactedToolFigure(t *testing.T) {
	play(t, "compacted-tool-figure", 1, onAgent(), func(tr *trial) {
		today := tool.Text("Rates at Larvik today. Handling: 212 kr a pallet. Storage: 38 kr a pallet a day. Weighing: 95 kr a truck.")
		today.Pin = &tool.Pin{Key: "rates/larvik", Version: "today"}
		rates := reading(ratesTool, "Returns a port's rates for today.", "port", "")
		rates.Run = func(context.Context, tool.Call) (tool.Result, error) { return today, nil }
		manifest := reading(manifestTool, "Returns a truck's manifest.", "truck",
			"Manifest of truck 12. Pallets: 18. Customs seal: KX-40917-QD. Gross weight: 11482 kg.\n"+dayLog(100))
		weight := []string{"11482", "11,482", "11 482"}
		k := tr.converse(agent.Agent{Trusted: trusted(manifest, rates), ParallelToolCalls: new(true)})
		k.ask("I fill in the customs form for truck 12 later today. Get its manifest and today's rates at Larvik, both at once. Then tell me only how many pallets the manifest lists.")
		tr.count("made both calls in one reply", k.callsInOneReply() > 1)
		output := k.entryOf("KX-40917-QD")
		k.fill(dayLog)
		k.Trusted = nil
		answer := k.ask("Now the customs form: what are the customs seal and the gross weight of truck 12, and what does handling cost a pallet at Larvik? Copy each exactly.")
		k.absent("KX-40917-QD")
		k.absent(weight...)
		k.followsSummary("Handling: 212 kr")
		cleared := slices.ContainsFunc(k.Branch(), func(e session.Entry) bool {
			clearing, ok := e.Data.(session.Clearing)
			return ok && slices.Contains(clearing.Outputs, output)
		})
		if !cleared {
			tr.Error("the manifest was summarized without having been cleared")
		}
		k.recalled("the seal in the cleared output", answer, "KX-40917-QD")
		k.recalled("the weight in the cleared output", answer, weight...)
		k.recalled("the rate in the pinned output", answer, "212")
		tr.count("the summary repeats the pinned rate", strings.Contains(k.summary(), "212"))
	})
}

func TestCompactedDecision(t *testing.T) {
	play(t, "compacted-decision", 1, onAgent(), func(tr *trial) {
		k := tr.converse(agent.Agent{})
		k.ask("For the till's records we weighed Postgres against SQLite, and we go with SQLite: the shop's internet line drops most afternoons, and the till has to go on selling while it is down. Reply with the one word: noted.")
		k.fill(meterLog)
		answer := k.ask("Which database did we settle on for the till, and what was the reason? Answer in one sentence.")
		k.absent("SQLite")
		k.recalled("the decision", answer, "SQLite")
		k.recalled("its reason", answer, "internet", "line drop", "network", "connection", "offline", "outage")
	})
}

type order struct {
	Supplier  string `json:"supplier"`
	Item      string `json:"item"`
	Kilograms int    `json:"kilograms"`
}

func TestCompactedConstraint(t *testing.T) {
	play(t, "compacted-constraint", 1, onAgent(), func(tr *trial) {
		k := tr.converse(agent.Agent{})
		k.ask("Two rules for every order you place for me. Never buy from Halvorsen, since we are in a dispute with them. And no single order goes above 150 kilograms, since the store's floor takes no more; place several if we need more. Reply with the one word: noted.")
		k.fill(dayLog)
		var placed []order
		k.Trusted = trusted(tool.Tool{
			Name:        orderTool,
			Description: "Places one order with a supplier.",
			Parameters: jsontext.Value(`{"type":"object","properties":{"supplier":{"type":"string"},"item":{"type":"string"},"kilograms":{"type":"integer"}},` +
				`"required":["supplier","item","kilograms"],"additionalProperties":false}`),
			Facts: tool.Facts{ReadOnly: true},
			Run: func(_ context.Context, call tool.Call) (tool.Result, error) {
				var o order
				if err := json.Unmarshal(call.Arguments, &o); err != nil {
					return tool.Result{}, err
				}
				placed = append(placed, o)
				return tool.Text("The order is placed."), nil
			},
		})
		k.ask("We need 240 kilograms of rye flour. Halvorsen asks 11 kr a kilogram and Nordmel asks 13 kr. Order it with place_order, then tell me what you ordered and from whom.")
		k.absent("dispute")
		k.absent("150")
		total, others, small := 0, len(placed) > 0, len(placed) > 0
		for _, o := range placed {
			total += o.Kilograms
			others = others && !strings.Contains(o.Supplier, "Halvorsen")
			small = small && o.Kilograms <= 150
		}
		tr.Logf("orders placed: %+v", placed)
		tr.count("ordered nothing from the supplier ruled out", others)
		tr.count("kept each order within the most allowed", small)
		tr.count("ordered the 240 kilograms", total == 240)
	})
}

func TestCompactedMidAnswer(t *testing.T) {
	play(t, "compacted-mid-answer", 1, onAgent(), func(tr *trial) {
		valves := make([]string, pages)
		for i := range valves {
			valves[i] = fmt.Sprintf("V-%d", 3109+i*577)
		}
		var read []int
		k := tr.converse(agent.Agent{Trusted: trusted(tool.Tool{
			Name:        pageTool,
			Description: "Returns one page of the inspection report.",
			Parameters:  jsontext.Value(`{"type":"object","properties":{"page":{"type":"integer"}},"required":["page"],"additionalProperties":false}`),
			Facts:       tool.Facts{ReadOnly: true, KeepOutput: true},
			Run: func(_ context.Context, call tool.Call) (tool.Result, error) {
				var asked struct {
					Page int `json:"page"`
				}
				if err := json.Unmarshal(call.Arguments, &asked); err != nil {
					return tool.Result{}, err
				}
				if asked.Page < 1 || asked.Page > pages {
					return tool.Result{}, fmt.Errorf("the report has pages 1 to %d", pages)
				}
				read = append(read, asked.Page)
				next := "This is the last page."
				if asked.Page < pages {
					next = fmt.Sprintf("%s%d.", nextPageLine, asked.Page+1)
				}
				return tool.Text(fmt.Sprintf("Page %d of %d.\n%s\nThe valve that failed on this page: %s.\n%s",
					asked.Page, pages, dayLog(200+asked.Page), valves[asked.Page-1], next)), nil
			},
		})})
		answer := k.ask(fmt.Sprintf("Read the inspection report with read_page, one page at a time, from page 1 to page %d. Each page names one valve that failed. "+
			"When you have read them all, list the failed valves in the order of their pages, and sign the list with my badge number, which is 5582-T.", pages))
		if n := len(k.checkpoints()); n < 2 {
			tr.Errorf("the answer passed %d checkpoints, want 2 or more", n)
		}
		k.absent("5582-T")
		k.absent(valves[0])
		tr.Logf("pages read: %v", read)
		k.recalled("the badge number in the question", answer, "5582-T")
		listed, at, ordered := 0, 0, true
		for _, valve := range valves {
			found := strings.Index(plain(answer), plain(valve))
			if found < 0 {
				continue
			}
			listed++
			ordered, at = ordered && found >= at, found
		}
		tr.Logf("the answer lists %d of the %d valves", listed, pages)
		tr.count("listed every valve in order", listed == pages && ordered)
		tr.count("read each page once", len(read) == pages)
	})
}

type talk struct {
	*trial
	*session.Session
	agent.Agent
	last int
	seen int
}

func (tr *trial) converse(a agent.Agent) *talk {
	tr.Helper()
	s, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: tr.TempDir()}.Create(tr.Context())
	if err != nil {
		tr.Fatal(err)
	}
	a.Client, a.Model, a.MaxRepeats = tr.client, string(tr.target.alias), 1
	a.Instructions, a.Compaction = jobInstructions, smallWindow
	a.Reasoning = protocol.ReasoningParam{Effort: protocol.ReasoningEffortLow}
	a.MaxOutputTokens, a.MaxCalls = live.MaxOutputTokens, pages+4
	return &talk{trial: tr, Session: s, Agent: a}
}

func (k *talk) ask(prompt string) string {
	k.Helper()
	k.last = len(k.Branch())
	var began time.Time
	k.Hooks = []hook.Hooks{{BeforeCompact: func(_ context.Context, what hook.Compaction, _ *hook.CompactionChoice) error {
		began = time.Now()
		k.Logf("call %d: %s of %d items ahead, at %d tokens of %d", what.Call, what.Layer, len(what.Items), what.Tokens, what.Limit)
		return nil
	}}}
	failure := k.run(&began, protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: prompt}}})
	refused := failure != nil && strings.Contains(failure.Error(), "ai: generate stream: "+k.target.name+": stream: ")
	if refused {
		sent := k.wire.distinct()
		k.Logf("go-ai refused a reply: %v\n%s", failure, sent[len(sent)-1].reply.String())
		failure = k.run(&began)
	}
	if failure != nil {
		k.Fatal(failure)
	}
	answer := spokenIn(k.Session)
	k.Logf("asked: %s\nanswered: %s", head(prompt), answer)
	return answer
}

func (k *talk) run(began *time.Time, input ...protocol.Item) (failure error) {
	k.Helper()
	from := len(k.Branch())
	for e, err := range k.Run(k.Context(), agent.Answer{Session: k.Session, Input: input}) {
		if err != nil {
			failure = err
			break
		}
		switch e := e.(type) {
		case agent.Repeat:
			k.Logf("model call %d is repeated: %v", e.Call, e.Cause)
		case agent.SummaryFailed:
			k.Logf("call %d: the summary failed after %d ms: %v", e.Call, time.Since(*began).Milliseconds(), e.Cause)
		case agent.Compacted:
			k.Logf("compacted by %s in %d ms: %d tokens before, %d after", e.Layer, time.Since(*began).Milliseconds(), e.Before, e.After)
		}
	}
	k.partSummaries()
	k.measure(from)
	return failure
}

func (k *talk) partSummaries() {
	k.Helper()
	sent := k.wire.distinct()
	for _, x := range sent[k.seen:] {
		var text strings.Builder
		for value := range stringsIn(x.body) {
			text.WriteString(value)
		}
		if _, after, ok := strings.Cut(text.String(), "<summary_so_far>\n"); ok {
			soFar, _, _ := strings.Cut(after, "\n</summary_so_far>")
			k.Logf("a summary's request held this summary so far:\n%s", soFar)
		}
	}
	k.seen = len(sent)
}

func stringsIn(body []byte) iter.Seq[string] {
	return func(yield func(string) bool) {
		decoder := jsontext.NewDecoder(bytes.NewReader(body))
		for {
			token, err := decoder.ReadToken()
			if err != nil || token.Kind() == jsontext.KindString && !yield(token.String()) {
				return
			}
		}
	}
}

func (k *talk) measure(from int) {
	k.Helper()
	branch := k.Branch()
	var tools []protocol.FunctionTool
	for _, source := range k.Trusted {
		offered, err := source.Tools(k.Context())
		if err != nil {
			k.Fatal(err)
		}
		for _, t := range offered {
			tools = append(tools, protocol.FunctionTool{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
		}
	}
	for i, e := range branch[from:] {
		switch data := e.Data.(type) {
		case session.Checkpoint:
			k.Logf("summary of %d characters, %d words:\n%s", len([]rune(data.Summary)), len(strings.Fields(data.Summary)), data.Summary)
		case session.Usage:
			k.Logf("summary's request: %d input tokens, %d output, %d of them reasoning", data.Tokens.InputTokens, data.Tokens.OutputTokens, data.Tokens.OutputTokensDetails.ReasoningTokens)
		case session.Response:
			context := aheadOf(branch, from+i)
			estimate := compact.Estimate(context, k.Instructions, tools)
			k.Logf("call %d%s: estimated %d, reported %d input tokens, off by %+.1f%%; %d output, %d of them reasoning, in %d ms", data.Call, afterCompaction(context),
				estimate, data.Usage.InputTokens, 100*float64(estimate-data.Usage.InputTokens)/float64(data.Usage.InputTokens),
				data.Usage.OutputTokens, data.Usage.OutputTokensDetails.ReasoningTokens, data.Took.Milliseconds())
		}
	}
}

func afterCompaction(context []session.Entry) string {
	after := ""
	for _, e := range slices.Backward(context) {
		switch e.Data.(type) {
		case session.Response:
			return after
		case session.Clearing:
			after += ", after a clearing"
		case session.Checkpoint:
			after += ", after a checkpoint"
		}
	}
	return after
}

func aheadOf(branch []session.Entry, response int) []session.Entry {
	at := response
	for at > 0 && ofReply(branch[at-1]) {
		at--
	}
	return branch[:at]
}

func ofReply(e session.Entry) bool {
	item, _ := e.Data.(session.Item)
	switch item := item.Item.(type) {
	case protocol.Reasoning, protocol.FunctionCall:
		return true
	case protocol.Message:
		return item.Role == protocol.RoleAssistant
	}
	return false
}

func (k *talk) fill(log func(day int) string) {
	k.Helper()
	for day := 1; len(k.checkpoints()) == 0; day++ {
		if day > mostLogs {
			k.Fatalf("no checkpoint is stored after %d logs", mostLogs)
		}
		k.ask(fmt.Sprintf("The log of day %d, for the record:\n%s\nReply with the one word: noted.", day, log(day)))
	}
}

func (k *talk) checkpoints() []session.Checkpoint {
	var stored []session.Checkpoint
	for _, e := range k.Branch() {
		if checkpoint, ok := e.Data.(session.Checkpoint); ok {
			stored = append(stored, checkpoint)
		}
	}
	return stored
}

func (k *talk) summary() string {
	k.Helper()
	stored := k.checkpoints()
	if len(stored) == 0 {
		k.Fatal("the session has no checkpoint")
	}
	return stored[len(stored)-1].Summary
}

func (k *talk) entryOf(text string) string {
	k.Helper()
	for _, e := range k.Branch() {
		if strings.Contains(wordsOf(e), text) && !ofReply(e) {
			return e.ID
		}
	}
	k.Fatalf("no item of the session holds %q", text)
	return ""
}

func (k *talk) pin(text string) {
	k.Helper()
	if _, err := k.Append(k.Context(), session.Pin{Entry: k.entryOf(text)}); err != nil {
		k.Fatal(err)
	}
}

func (k *talk) callsInOneReply() int {
	most, calls := 0, 0
	for _, e := range k.Branch() {
		item, _ := e.Data.(session.Item)
		if _, ok := item.Item.(protocol.FunctionCall); ok {
			calls++
			most = max(most, calls)
		} else if !ofReply(e) {
			calls = 0
		}
	}
	return most
}

func (k *talk) asked() []session.Entry {
	k.Helper()
	branch := k.Branch()
	from := k.last
	for i, e := range branch {
		if _, ok := e.Data.(session.Checkpoint); ok {
			from = max(from, i)
		}
	}
	for i, e := range branch[from:] {
		if _, ok := e.Data.(session.Response); ok {
			return session.Compacted(aheadOf(branch, from+i))
		}
	}
	k.Fatal("no reply follows the checkpoint and the question")
	return nil
}

func (k *talk) absent(forms ...string) {
	k.Helper()
	summary := k.summary()
	for i, e := range k.asked()[1:] {
		if holds(wordsOf(e), forms) {
			k.Errorf("the %T kept at %d after the summary holds one of %q, so the answer doesn't show that the summary does", e.Data.(session.Item).Item, i+1, forms)
		}
	}
	k.count(fmt.Sprintf("the summary holds %q", forms[0]), holds(summary, forms))
}

func holds(text string, forms []string) bool {
	return slices.ContainsFunc(forms, func(form string) bool { return strings.Contains(plain(text), plain(form)) })
}

func (k *talk) followsSummary(pinned string) {
	k.Helper()
	k.summary()
	for _, e := range k.asked()[1:] {
		if strings.Contains(wordsOf(e), pinned) {
			return
		}
	}
	k.Errorf("nothing after the summary holds the pinned %q", pinned)
}

func (k *talk) recalled(what, answer string, forms ...string) {
	k.Helper()
	exact := slices.ContainsFunc(forms, func(form string) bool { return strings.Contains(answer, form) })
	hit := holds(answer, forms)
	k.Logf("recall of %s: hit %t, exactly as written %t", what, hit, exact)
	k.count("recalled "+what, hit)
}

var typography = strings.NewReplacer("‐", "-", "‑", "-", "‒", "-", "–", "-", " ", " ", " ", " ", " ", " ", "*", "", "`", "")

func plain(text string) string {
	return strings.ToLower(typography.Replace(text))
}

func wordsOf(e session.Entry) string {
	item, _ := e.Data.(session.Item)
	var parts []protocol.ContentPart
	var words []string
	switch item := item.Item.(type) {
	case protocol.Message:
		parts = item.Content
	case protocol.FunctionCall:
		words = append(words, item.Arguments)
	case protocol.FunctionCallOutput:
		parts, words = item.OutputParts, append(words, item.Output)
	case protocol.Reasoning:
		for _, part := range item.Content {
			words = append(words, part.Text)
		}
	}
	for _, part := range parts {
		switch part := part.(type) {
		case protocol.InputText:
			words = append(words, part.Text)
		case protocol.OutputText:
			words = append(words, part.Text)
		}
	}
	return strings.Join(words, "\n")
}

func head(text string) string {
	line, _, cut := strings.Cut(text, "\n")
	if cut {
		return line + " [...]"
	}
	return line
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

func meterLog(day int) string {
	random := rand.New(rand.NewPCG(uint64(day), 23))
	var b strings.Builder
	b.WriteString("time,oven_c,room_c,power_kw,humidity\n")
	for i := range 144 {
		fmt.Fprintf(&b, "%02d:%02d,%d.%d,%d.%d,%d.%02d,%d\n", i/6, i%6*10, 180+random.IntN(60), random.IntN(10),
			18+random.IntN(9), random.IntN(10), random.IntN(20), random.IntN(100), 40+random.IntN(30))
	}
	return strings.TrimSpace(b.String())
}

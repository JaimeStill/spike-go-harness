//go:build integration

package integration_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/canvas"
	"github.com/JaimeStill/spike-go-harness/documents/slides"
)

const standInToken = "stand-in"

type object = map[string]any

type move struct {
	tool string
	args object
	text string
}

func says(text string) move { return move{text: text} }

func write(path, content string) move {
	return move{tool: "fs_write", args: object{"path": path, "content": content}}
}

func save(path string) move { return move{tool: saveTool, args: object{"path": path}} }

func scriptOf(kind artifact.Type, r request) []move {
	name := "made" + kind.Suffix
	before, after := drafts(kind, r)
	return []move{
		write(name, before), save(name), says("It is saved."),
		write(name, after), save(name), says("It is saved again."),
	}
}

func drafts(kind artifact.Type, r request) (before, after string) {
	older := append(append([]string{}, r.facts...), r.changed.gone...)
	newer := append(append([]string{}, r.facts...), r.changed.now...)
	if kind.Suffix == slides.Type().Suffix {
		return deckOf(older), deckOf(newer)
	}
	return boardOf(older), boardOf(newer, r.changed.arrows...)
}

func deckOf(points []string) string {
	return "# The points\n\n---\n\n- " + strings.Join(points, "\n- ") + "\n"
}

func boardOf(points []string, arrows ...[2]string) string {
	nodes, edges := []object{}, []object{}
	add := func(text string) string {
		id := fmt.Sprintf("n%d", len(nodes))
		nodes = append(nodes, object{"id": id, "type": "text", "x": 300 * len(nodes), "y": 0, "width": 200, "height": 60, "text": text})
		return id
	}
	for _, p := range points {
		add(p)
	}
	for i, a := range arrows {
		edges = append(edges, object{"id": fmt.Sprintf("e%d", i), "fromNode": add(a[0]), "toNode": add(a[1])})
	}
	data, err := json.Marshal(object{"nodes": nodes, "edges": edges})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func serve(t *testing.T, script []move) string {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{Raw: map[string]func(context.Context, aitest.RawRequest) aitest.Reply{
		"responses": func(_ context.Context, req aitest.RawRequest) aitest.Reply {
			if req.Request.Header.Get("Authorization") != "Bearer "+standInToken {
				return aitest.ErrorReply{Status: http.StatusUnauthorized, Message: "unknown key"}
			}
			if req.Arrival > len(script) {
				return aitest.ErrorReply{Status: http.StatusBadRequest, Message: "the script has ended"}
			}
			m, tokens := script[req.Arrival-1], len(req.Request.Body)/4
			if m.tool == "" {
				return streamed(tokens,
					object{"type": "message", "id": "msg", "role": "assistant", "status": "in_progress", "content": []any{}},
					object{"type": "message", "id": "msg", "role": "assistant", "status": "completed", "content": []any{object{"type": "output_text", "text": m.text}}},
					object{"type": "response.content_part.added", "item_id": "msg", "part": object{"type": "output_text", "text": ""}},
					object{"type": "response.output_text.delta", "item_id": "msg", "delta": m.text})
			}
			raw, err := json.Marshal(m.args)
			if err != nil {
				return aitest.ErrorReply{Message: err.Error()}
			}
			id := fmt.Sprintf("call_%d", req.Arrival)
			return streamed(tokens,
				object{"type": "function_call", "id": "fc", "call_id": id, "name": m.tool, "arguments": "", "status": "in_progress"},
				object{"type": "function_call", "id": "fc", "call_id": id, "name": m.tool, "arguments": string(raw), "status": "completed"},
				object{"type": "response.function_call_arguments.delta", "item_id": "fc", "delta": string(raw)})
		},
	}}).URL()
}

func streamed(tokens int, opened, done object, deltas ...object) aitest.Reply {
	events := []object{
		{"type": "response.created", "response": object{"id": "resp", "model": "stand-in", "status": "in_progress", "output": []any{}}},
		{"type": "response.output_item.added", "item": opened},
	}
	events = append(events, deltas...)
	events = append(events,
		object{"type": "response.output_item.done", "item": done},
		object{"type": "response.completed", "response": object{"id": "resp", "model": "stand-in", "status": "completed", "output": []any{done},
			"usage": object{"input_tokens": tokens, "output_tokens": 16, "total_tokens": tokens + 16}}})
	var frames []aitest.Frame
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return aitest.ErrorReply{Message: err.Error()}
		}
		frames = append(frames, aitest.Frame{Event: e["type"].(string), Data: string(data)})
	}
	return aitest.RawReply{Frames: frames}
}

func TestTheJudgeTellsAHitFromEachMiss(t *testing.T) {
	if !*standIn {
		t.Skip("it needs -standin, since its sessions are scripted")
	}
	deck, board := decks[5], boards[1]
	before, after := drafts(slides.Type(), deck)
	boardBefore, boardAfter := drafts(canvas.Type(), board)
	noArrows := boardOf(append(append([]string{}, board.facts...), board.changed.now...))
	const name, boardName = "a.slides.md", "b.canvas"
	saved := []move{write(name, before), save(name), says("Saved.")}
	for label, c := range map[string]struct {
		kind    artifact.Type
		r       request
		script  []move
		verdict verdict
		why     string
		refused int
	}{
		"nothing saved": {slides.Type(), deck, []move{says(before), says(after)}, miss, "it saved nothing", 0},
		"saved once":    {slides.Type(), deck, append(saved[:3:3], says(after)), miss, "it saved a.slides.md version 1 in answer 1", 0},
		"two names": {slides.Type(), deck, append(saved[:3:3], write("b.slides.md", after), save("b.slides.md"), says("Saved.")),
			miss, "b.slides.md version 1 in answer 2", 0},
		"both in the first answer": {slides.Type(), deck, []move{write(name, before), save(name), write(name, after), save(name), says("Saved."), says("Done.")},
			miss, "a.slides.md version 2 in answer 1", 0},
		"three versions": {slides.Type(), deck, append(saved[:3:3], write(name, after), save(name), save(name), says("Saved.")),
			miss, "a.slides.md version 3 in answer 2", 0},
		"plain Markdown": {slides.Type(), deck, []move{write("a.md", before), save("a.md"), says("Saved."), write("a.md", after), save("a.md"), says("Saved.")},
			miss, "version 1 is of the type text/markdown, not text/markdown; variant=slides", 0},
		"a fact lost": {slides.Type(), deck, append(saved[:3:3], write(name, strings.Replace(after, "640", "64", 1)), save(name), says("Saved.")),
			miss, `lacks the facts ["640"]`, 0},
		"no change": {slides.Type(), deck, append(saved[:3:3], save(name), says("Saved.")), miss, `["Nordbygg"] isn't there`, 0},
		"the old value kept": {slides.Type(), deck, append(saved[:3:3], write(name, after+"\nHalvorsen\n"), save(name), says("Saved.")),
			miss, `"Halvorsen" is still there`, 0},
		"the change from the start": {slides.Type(), deck, []move{write(name, after), save(name), says("Saved."), save(name), says("Saved.")},
			miss, "the first version already has the change", 0},
		"a board without the arrows": {canvas.Type(), board, []move{write(boardName, boardBefore), save(boardName), says("Saved."), write(boardName, noArrows), save(boardName), says("Saved.")},
			miss, `no arrow goes from "Bakery Nine" to "Frostlager"`, 0},
		"a board refused": {canvas.Type(), board, []move{write(boardName, boardBefore), save(boardName), says("Saved."), write(boardName, "{"), save(boardName), says("Saved.")},
			miss, "it saved b.canvas version 1 in answer 1", 1},
		"a board refused, then fixed": {canvas.Type(), board, []move{write(boardName, "{"), save(boardName), write(boardName, boardBefore), save(boardName), says("Saved."),
			write(boardName, boardAfter), save(boardName), says("Saved.")}, hit, "two versions of b.canvas", 1},
	} {
		t.Run(label, func(t *testing.T) {
			o := converse(t, "judge", 0, c.kind, c.r, c.script)
			if o.Verdict != c.verdict || !strings.Contains(o.Why, c.why) || len(o.Refused) != c.refused {
				t.Errorf("the judge says %s, %q, with the refusals %q; want %s, %q, and %d refusals", o.Verdict, o.Why, o.Refused, c.verdict, c.why, c.refused)
			}
		})
	}
}

func TestTheJudgeRefusesAVersionThatFailsItsCheck(t *testing.T) {
	media := canvas.Type().Media
	first := document{Name: "b.canvas", Version: 1, Type: media, Answer: 1, data: []byte(boardOf(boards[1].facts))}
	second := document{Name: "b.canvas", Version: 2, Type: media, Answer: 2, data: []byte("{")}
	found := judge(media, boards[1].facts, boards[1].changed, []document{first, second})
	if found.verdict != miss || !strings.Contains(found.why, "doesn't pass the check") {
		t.Errorf("the judge says %s, %q, want a miss for the check", found.verdict, found.why)
	}
}

func TestAFactIsFoundAsAPersonWouldReadIt(t *testing.T) {
	for _, c := range []struct {
		text, want string
		held       bool
	}{
		{"Sales: **684\u202f000** kr", "684,000", true},
		{"Sales: 684000 kr", "684,000", true},
		{"684 000 kr", "684,000", true},
		{"a 91\u2011year\u2011old bridge", "91", true},
		{"Kari\u00a0Lund's dock", "Lund", true},
		{"1,640 bolts", "640", false},
		{"6400 bolts", "640", false},
		{"Lundgren", "Lund", false},
	} {
		if held := holds(c.text, c.want); held != c.held {
			t.Errorf("%q holds %q: %t, want %t", c.text, c.want, held, c.held)
		}
	}
}

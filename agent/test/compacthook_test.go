package agent_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type compacting func(what hook.Compaction, choice *hook.CompactionChoice) error

func beforeCompact(all ...compacting) []hook.Hooks {
	var sets []hook.Hooks
	for _, do := range all {
		sets = append(sets, hook.Hooks{BeforeCompact: func(_ context.Context, what hook.Compaction, choice *hook.CompactionChoice) error {
			return do(what, choice)
		}})
	}
	return sets
}

func called(what hook.Compaction) string {
	layer := string(what.Layer)
	if what.LastResort {
		layer = "last resort"
	}
	return fmt.Sprintf("%d %s of %d", what.Call, layer, len(what.Items))
}

func entryIDs(items []hook.StoredItem) []string {
	var ids []string
	for _, item := range items {
		ids = append(ids, item.Entry)
	}
	return ids
}

func TestAHookSkipsTheClearingAtOneModelCallAlone(t *testing.T) {
	client, sent := route(t, scripted(reading(t, "c1", 100, 10), reading(t, "c2", 690, 11), reading(t, "c3", 690, 11), textReply(t, "Done.")), summedInTurn(t))
	s, w, in := watching(t, user("hi"))
	var seen []string
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4, Compaction: tight, Trusted: sources(reader(tool.Facts{}))}
	a.Hooks = beforeCompact(func(what hook.Compaction, choice *hook.CompactionChoice) error {
		seen = append(seen, called(what))
		if what.Layer == hook.LayerClearing {
			choice.Skip = what.Call == 3
			if got, want := entryIDs(what.Items), []string{outputEntry(t, in.Session, "c1")}; what.Call == 3 && !slices.Equal(got, want) {
				t.Errorf("the hook got the entries %q, want %q", got, want)
			}
			if out, ok := what.Items[0].Item.(protocol.FunctionCallOutput); !ok || text(out) != long || what.Limit != 900 || what.Tokens <= 900 || what.Earlier != "" {
				t.Errorf("the hook got %+v, want the output as it was stored, past the limit of 900", what)
			}
			return nil
		}
		choice.Skip = true
		return nil
	})
	r := answered(t, a.Run(t.Context(), in))
	if want := []string{"3 clearing of 1", "3 checkpoint of 3", "4 clearing of 2"}; !slices.Equal(seen, want) {
		t.Errorf("the hook was called with %q, want %q", seen, want)
	}
	models, _ := sent.requests()
	checkOutputsSent(t, "the request of the skip", models[2], long, long)
	checkOutputsSent(t, "the next", models[3], clearedNote, clearedNote, long)
	if got := compactions(r); len(got) != 1 || got[0].Layer != agent.LayerClearing {
		t.Errorf("the compactions are %+v, want the second clearing", got)
	}
	if n := len(clearings(open(t, s, in.Session.ID()))); n != 1 || !slices.ContainsFunc(w.batches, func(b []string) bool { return slices.Equal(b, []string{"clearing"}) }) {
		t.Errorf("%d clearings in %q, want one", n, w.batches)
	}
}

func TestAHookSkipsTheCheckpointAndWithItTheLastResort(t *testing.T) {
	for _, skipped := range []string{"", "clearing", "checkpoint", "last resort"} {
		t.Run("skipping "+skipped, func(t *testing.T) {
			large := strings.Repeat("long", 700)
			big := reader(tool.Facts{})
			big.Run = returning(large, new([]string))
			replies := toolReply(t, call{"c2", "read", `{}`}, call{"c3", "read", `{}`})
			client, sent := route(t, scripted(reading(t, "c1", 10, 1), reporting(t, 2_000, 1, replies), textReply(t, "Done.")), summedInTurn(t))
			_, _, in := watching(t, user("the question "+words))
			var seen []string
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: compact.Settings{Window: 2_450, Reserve: 1_000, Keep: 10}, Trusted: sources(big)}
			a.Hooks = beforeCompact(func(what hook.Compaction, choice *hook.CompactionChoice) error {
				seen = append(seen, called(what))
				choice.Skip = skipped != "" && strings.Contains(called(what), skipped)
				return nil
			})
			r := answered(t, a.Run(t.Context(), in))
			models, summaries := sent.requests()
			all := []string{"3 clearing of 1", "3 checkpoint of 3", "3 last resort of 1"}
			wantSeen, wantSums, unread := all, true, clearedNote
			switch skipped {
			case "clearing":
				wantSeen, unread = all[:2], large
			case "checkpoint":
				wantSeen, wantSums, unread = all[:2], false, large
			case "last resort":
				unread = large
			}
			if !slices.Equal(seen, wantSeen) {
				t.Errorf("the hook was called with %q, want %q", seen, wantSeen)
			}
			if len(summaries) > 0 != wantSums || len(checkpoints(in.Session)) > 0 != wantSums || len(failures(r)) != 0 {
				t.Errorf("%d summary requests, %d checkpoints, and the failures %+v, want a summary: %v", len(summaries), len(checkpoints(in.Session)), failures(r), wantSums)
			}
			want := []string{unread, large}
			if !wantSums {
				want = []string{clearedNote, large, large}
			}
			checkOutputsSent(t, "the request", models[2], want...)
		})
	}
}

func TestASuppliedSummarySendsNoRequest(t *testing.T) {
	client, sent := route(t, scripted(reading(t, "c1", 5_000, 1), textReply(t, "Done.")), summedInTurn(t))
	s, w, in := watching(t)
	in = past(t, s, in)
	w.batches = nil
	var earlier []string
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Compaction: small, Trusted: sources(reader(tool.Facts{}))}
	a.Hooks = beforeCompact(func(what hook.Compaction, choice *hook.CompactionChoice) error {
		earlier = append(earlier, what.Earlier)
		choice.Summary = fmt.Sprintf("\nH%d\n", len(earlier))
		return nil
	})
	r := answered(t, a.Run(t.Context(), in))
	models, summaries := sent.requests()
	if len(summaries) != 0 || !slices.Equal(earlier, []string{"", "H1"}) {
		t.Errorf("%d summary requests over the earlier summaries %q, want none over none and then H1", len(summaries), earlier)
	}
	checkBatches(t, w, []string{"begin", "item"}, []string{"checkpoint"}, []string{"item", "response"}, []string{"tool_start"}, []string{"item"},
		[]string{"checkpoint"}, []string{"item", "response", "end"})
	if got := sentLine(models[1]); !slices.Equal(got, []string{"user summary H2", "assistant", "tool longlonglong"}) {
		t.Errorf("the request holds %q, want the hook's summary", got)
	}
	stored, told := checkpoints(in.Session), compactions(r)
	if len(stored) != 2 || len(told) != 2 || stored[0].Summary != "H1" || told[0] != (agent.Compacted{Layer: agent.LayerCheckpoint, Before: stored[0].Before, After: stored[0].After}) {
		t.Errorf("stored %+v and yielded %+v, want each summary, its event with its estimates", stored, told)
	}
	checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: {InputTokens: 5_010, OutputTokens: 6, TotalTokens: 16}})
}

func TestTheSetsBeforeACompactionRunInOrder(t *testing.T) {
	for name, c := range map[string]struct {
		second  func(choice *hook.CompactionChoice)
		summary string
	}{
		"the second replaces the first's": {func(choice *hook.CompactionChoice) { choice.Summary += " and second" }, "first and second"},
		"the second undoes it":            {func(choice *hook.CompactionChoice) { *choice = hook.CompactionChoice{} }, "S1"},
		"the second blanks it":            {func(choice *hook.CompactionChoice) { choice.Summary = " \n" }, "S1"},
		"the second skips":                {func(choice *hook.CompactionChoice) { choice.Skip = true }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
			s, _, in := watching(t)
			in = past(t, s, in)
			var order []string
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}
			a.Hooks = beforeCompact(
				func(what hook.Compaction, choice *hook.CompactionChoice) error {
					order = append(order, "first")
					choice.Summary = "first"
					what.Items[0].Item.(protocol.Message).Content[0] = protocol.InputText{Text: "changed"}
					what.Items[0] = hook.StoredItem{}
					return nil
				},
				func(what hook.Compaction, choice *hook.CompactionChoice) error {
					order = append(order, "second")
					if asked, ok := what.Items[0].Item.(protocol.Message); choice.Summary != "first" || choice.Skip || !ok || !strings.HasPrefix(asked.Content[0].(protocol.InputText).Text, "the old question") {
						t.Errorf("the second set got the choice %+v and %+v, want the first's and the items as stored", *choice, what.Items)
					}
					c.second(choice)
					return nil
				},
			)
			a.Hooks = slices.Insert(a.Hooks, 1, hook.Hooks{})
			answered(t, a.Run(t.Context(), in))
			if !slices.Equal(order, []string{"first", "second"}) {
				t.Errorf("the sets ran as %q, want each once, in order", order)
			}
			got := ""
			if all := checkpoints(in.Session); len(all) == 1 {
				got = all[0].Summary
			}
			_, summaries := sent.requests()
			if got != c.summary || len(summaries) > 0 != (c.summary == "S1") {
				t.Errorf("the summary is %q after %d requests, want %q", got, len(summaries), c.summary)
			}
			for _, req := range summaries {
				if strings.Contains(history(t, req), "changed") {
					t.Error("what a set changed reached the summary's request")
				}
			}
		})
	}
}

func TestABeforeCompactErrorEndsTheAnswerWithNothingOfItStored(t *testing.T) {
	for _, layer := range []hook.Layer{hook.LayerClearing, hook.LayerCheckpoint} {
		for _, panics := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, panics %v", layer, panics), func(t *testing.T) {
				boom := errors.New("boom")
				client, sent := route(t, scripted(reading(t, "c1", 10, 1), reading(t, "c2", 5_000, 1), textReply(t, "never")), summedInTurn(t))
				s, w, in := watching(t, user("the question "+words))
				later := 0
				a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: compact.Settings{Window: 400, Reserve: 100, Keep: 50}, Trusted: sources(reader(tool.Facts{}))}
				a.Hooks = beforeCompact(
					func(what hook.Compaction, choice *hook.CompactionChoice) error {
						if what.Layer != layer {
							return nil
						}
						choice.Summary = "never"
						if panics {
							panic(boom)
						}
						return boom
					},
					func(what hook.Compaction, _ *hook.CompactionChoice) error {
						if what.Layer == layer {
							later++
						}
						return nil
					},
				)
				r, raised := raising(t, a.Run(t.Context(), in))
				if panics && raised != any(boom) || !panics && (raised != nil || !errors.Is(r.err, boom) || !strings.Contains(r.err.Error(), fmt.Sprintf("hook 0's BeforeCompact, layer %s", layer)) || !strings.Contains(r.err.Error(), "model call 3")) {
					t.Errorf("raised %v, error %v, want the hook's, with its place", raised, r.err)
				}
				models, summaries := sent.requests()
				if len(models) != 2 || len(summaries) != 0 || later != 0 {
					t.Errorf("%d model calls, %d summary requests, and the later set called %d times, want 2, none, and never", len(models), len(summaries), later)
				}
				held := open(t, s, in.Session.ID())
				if n := len(checkpoints(held)); n != 0 || len(clearings(held)) > 0 != (layer == hook.LayerCheckpoint) {
					t.Errorf("stored %d checkpoints and %d clearings in %q, want what came before the error alone", n, len(clearings(held)), w.batches)
				}
				if last, _ := held.Last(); last.Data != session.Data(session.End{Outcome: session.Failed}) {
					t.Errorf("the session ends with %+v, want the failed answer's End", last.Data)
				}
			})
		}
	}
}

func TestTheHookIsNotCalledWithNothingToCompact(t *testing.T) {
	for name, settings := range map[string]compact.Settings{
		"with no window":   {},
		"within the limit": {Window: 100_000},
		"all of it kept":   {Window: 3_000, Reserve: 1_000, Keep: 10_000},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			s, _, in := watching(t)
			in = past(t, s, in)
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: settings}
			a.Hooks = beforeCompact(func(what hook.Compaction, _ *hook.CompactionChoice) error {
				t.Errorf("the hook was called for %+v, want no call", what)
				return nil
			})
			answered(t, a.Run(t.Context(), in))
		})
	}
}

func TestTheHookRunsOnceForASummaryInPartsAndNotForWhatIsPinned(t *testing.T) {
	client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
	s, _, in := watching(t, user(rules))
	pinned := in.Session.Branch()[0]
	for i := range 6 {
		add(t, in.Session, session.Item{Item: user(fmt.Sprintf("older %d %s", i, strings.Repeat(words, 3)))})
	}
	in = past(t, s, in)
	add(t, in.Session, session.Pin{Entry: pinned.ID})
	runs := 0
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}
	a.Hooks = beforeCompact(func(what hook.Compaction, _ *hook.CompactionChoice) error {
		runs++
		if slices.Contains(entryIDs(what.Items), pinned.ID) || len(what.Items) != 8 {
			t.Errorf("the hook got %d items, want the 8 that aren't pinned", len(what.Items))
		}
		if _, summaries := sent.requests(); len(summaries) != 0 {
			t.Errorf("%d summary requests came before the hook, want none", len(summaries))
		}
		return nil
	})
	answered(t, a.Run(t.Context(), in))
	if _, summaries := sent.requests(); len(summaries) < 2 || runs != 1 {
		t.Errorf("the hook ran %d times for %d summary requests, want once for several", runs, len(summaries))
	}
}

func TestResumeCallsTheHookToo(t *testing.T) {
	ask := tool.Tool{Name: "ask", Run: returning("asked", new([]string))}
	client, sent := route(t, scripted(reporting(t, 5_000, 1, toolReply(t, call{"c1", "ask", `{}`})), textReply(t, "Done.")), summedInTurn(t))
	s, _, in := watching(t, user("the old question "+words), user("more "+words))
	runs := 0
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Compaction: small, Trusted: sources(ask)}
	a.Hooks = beforeCompact(func(what hook.Compaction, choice *hook.CompactionChoice) error {
		runs++
		choice.Summary = "H"
		return nil
	})
	answered(t, a.Run(t.Context(), in))
	if runs != 0 {
		t.Fatalf("the hook ran %d times ahead of the stop, want none", runs)
	}
	in.Session = open(t, s, in.Session.ID())
	answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	models, summaries := sent.requests()
	if runs != 1 || len(summaries) != 0 || !strings.HasPrefix(sentLine(models[1])[0], "user summary H") {
		t.Errorf("the hook ran %d times, %d summary requests, and the request holds %q, want the hook's summary", runs, len(summaries), sentLine(models[1]))
	}
}

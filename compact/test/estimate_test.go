package compact_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

const instructions = "Be brief."

var tools = []protocol.FunctionTool{{Name: "read", Description: "Reads.", Parameters: jsontext.Value(`{"type":"object"}`)}}

const fixed = 3 + 7

func characters(n int) protocol.InputText { return protocol.InputText{Text: strings.Repeat("é", n)} }

func said(parts ...protocol.ContentPart) session.Item {
	return session.Item{Item: protocol.Message{Role: protocol.RoleUser, Content: parts}}
}

func reports(input, output int) session.Response {
	return session.Response{Model: "agent", Usage: protocol.Usage{InputTokens: input, OutputTokens: output, TotalTokens: 99_999}}
}

func called(id, name string) session.Item {
	return session.Item{Item: protocol.FunctionCall{CallID: id, Name: name, Arguments: `{}`}}
}

func ran(t *testing.T, s *session.Session, name string, size int) session.Entry {
	t.Helper()
	made := add(t, s, called("c", name))[0]
	out := protocol.FunctionCallOutput{CallID: "c", OutputParts: []protocol.ContentPart{characters(size)}}
	return add(t, s, session.Item{Item: out, Answers: made.ID})[0]
}

func checkEstimate(t *testing.T, what string, s *session.Session, want int) {
	t.Helper()
	if got := compact.Estimate(s.Branch(), instructions, tools); got != want {
		t.Errorf("%s: Estimate = %d, want %d", what, got, want)
	}
}

func TestTheEstimateAddsWhatCameSinceTheLastReply(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		add(t, s, said(characters(4_000)), reports(9, 9), said(characters(4_000)), reports(500, 70))
		checkEstimate(t, "after a reply", s, 570)
		add(t, s, session.End{Outcome: session.Finished}, handed("vision", 1_000))
		checkEstimate(t, "after a handoff's usage", s, 570)
		add(t, s, said(characters(5), characters(4)))
		checkEstimate(t, "after 9 characters", s, 573)
		last := add(t, s, said(protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte("a"))}, protocol.InputAudio{Data: make([]byte, 64_001), Format: protocol.AudioFormatWAV}))[0]
		checkEstimate(t, "after an image and a clip", s, 573+1_200+65)
		forked, err := s.Fork(t.Context(), sessions, last.ID)
		if err != nil {
			t.Fatal(err)
		}
		checkEstimate(t, "in a fork, whose reply is a copy", forked, 573+1_200+65)
	})
}

func TestTheEstimateIsOfTheWholeCallUntilAReplyReportsIt(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	checkEstimate(t, "an empty branch", s, fixed)
	add(t, s, said(characters(40)), session.Item{Item: protocol.Reasoning{
		Content: []protocol.ReasoningText{{Text: "because."}}, Summary: []protocol.SummaryText{{Text: "why"}}, EncryptedContent: strings.Repeat("x", 100),
	}}, session.Item{Item: protocol.Reasoning{EncryptedContent: strings.Repeat("x", 16)}})
	checkEstimate(t, "with no reply", s, fixed+10+3+4)
	out := ran(t, s, "read", 4_000)
	add(t, s, session.Response{Model: "agent"})
	checkEstimate(t, "after a reply that reports nothing", s, fixed+17+2+1_000)
	add(t, s, reports(700, 30))
	checkEstimate(t, "after one that does", s, 730)
	add(t, s, session.Clearing{Outputs: []string{out.ID}}, said(characters(8)))
	note := (len(session.Compacted(s.Branch())[4].Data.(session.Item).Item.(protocol.FunctionCallOutput).Output) + 3) / 4
	if note < 10 || note > 50 {
		t.Fatalf("the note has %d tokens, want a short sentence's", note)
	}
	checkEstimate(t, "after a clearing", s, fixed+17+2+note+2)
	add(t, s, reports(60, 1))
	checkEstimate(t, "after the next reply", s, 61)
}

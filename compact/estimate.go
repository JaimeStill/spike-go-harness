package compact

import (
	"slices"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const (
	charactersPerToken = 4
	tokensPerImage     = 1_200
	bytesPerAudioToken = 1_000
)

// Estimate returns about how many tokens the next model call over branch holds, a whole branch as
// session.Session.Branch returns it, with instructions as its system prompt and tools as its tools.
//
// It starts from what the branch's last session.Response reports, whichever model replied and whether or not
// a fork copied it: its input and its output, which the next call sends back. It adds the items stored since.
// A session.Usage isn't counted.
//
// Where no Response reports the context as it now is, it estimates the whole call: instructions, tools, and
// every item that session.Compacted returns. That holds on a branch with no Response, when a session.Clearing
// or a session.Checkpoint follows the last one, and when the last one reports no tokens.
//
// What a session.Pin keeps is counted where Compacted has it. A Pin itself counts nothing.
//
// Text is counted at 4 characters a token, rounded up for each item and each tool, and an image at 1,200
// tokens, whether or not the model takes images. An audio clip is counted at a token for each 1,000 bytes,
// rounded up, which is 32 a second in a WAV of 16 kHz mono 16-bit PCM. Reasoning is counted by its text, or
// by its encrypted content when it has no text, and its summary.
func Estimate(branch []session.Entry, instructions string, tools []protocol.FunctionTool) int {
	if reported, since, ok := lastReport(branch); ok {
		return reported + tokensOf(since)
	}
	total := textTokens(instructions) + tokensOf(session.Compacted(branch))
	for _, t := range tools {
		total += textTokens(t.Name, t.Description, string(t.Parameters))
	}
	return total
}

func lastReport(branch []session.Entry) (tokens int, since []session.Entry, ok bool) {
	for i, e := range slices.Backward(branch) {
		switch data := e.Data.(type) {
		case session.Clearing, session.Checkpoint:
			return 0, nil, false
		case session.Response:
			tokens = data.Usage.InputTokens + data.Usage.OutputTokens
			return tokens, branch[i+1:], tokens > 0
		}
	}
	return 0, nil, false
}

func tokensOf(entries []session.Entry) int {
	total := 0
	for _, e := range entries {
		if item, ok := e.Data.(session.Item); ok {
			total += itemTokens(item)
		}
	}
	return total
}

func itemTokens(item session.Item) int {
	switch held := item.Item.(type) {
	case protocol.Message:
		return partsTokens(held.Content, item.Blobs)
	case protocol.FunctionCall:
		return textTokens(held.Name, held.Arguments)
	case protocol.FunctionCallOutput:
		return textTokens(held.Output) + partsTokens(held.OutputParts, item.Blobs)
	case protocol.Reasoning:
		var texts []string
		for _, part := range held.Content {
			texts = append(texts, part.Text)
		}
		if len(texts) == 0 {
			texts = append(texts, held.EncryptedContent)
		}
		for _, part := range held.Summary {
			texts = append(texts, part.Text)
		}
		return textTokens(texts...)
	}
	return 0
}

func partsTokens(parts []protocol.ContentPart, blobs []session.Blob) int {
	var texts []string
	media := 0
	for i, part := range parts {
		switch part := part.(type) {
		case protocol.InputText:
			texts = append(texts, part.Text)
		case protocol.OutputText:
			texts = append(texts, part.Text)
		case protocol.Refusal:
			texts = append(texts, part.Refusal)
		case protocol.InputImage:
			media += tokensPerImage
		case protocol.InputAudio:
			size := len(part.Data)
			for _, b := range blobs {
				if b.Part == i {
					size = int(b.Size)
				}
			}
			media += roundUp(size, bytesPerAudioToken)
		}
	}
	return textTokens(texts...) + media
}

func textTokens(texts ...string) int {
	characters := 0
	for _, text := range texts {
		characters += utf8.RuneCountInString(text)
	}
	return roundUp(characters, charactersPerToken)
}

func roundUp(n, per int) int {
	return (n + per - 1) / per
}

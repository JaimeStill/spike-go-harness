package session

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	headerKind     = "session/header"
	itemKind       = "session/item"
	responseKind   = "session/response"
	usageKind      = "session/usage"
	stopKind       = "session/stop"
	beginKind      = "session/begin"
	endKind        = "session/end"
	toolStartKind  = "session/tool_start"
	clearingKind   = "session/clearing"
	checkpointKind = "session/checkpoint"
	pinKind        = "session/pin"
	moveKind       = "session/move"
)

var versions = map[string]int{
	headerKind:     1,
	itemKind:       6,
	responseKind:   1,
	usageKind:      1,
	stopKind:       2,
	beginKind:      1,
	endKind:        1,
	toolStartKind:  1,
	clearingKind:   1,
	checkpointKind: 1,
	pinKind:        2,
	moveKind:       1,
}

type header struct{ origin Origin }

type move struct{ to string }

type node struct {
	Entry
	older bool
}

type located struct {
	at      store.Position
	content any
}

type headerPayload struct {
	Fork  *forkPayload  `json:"fork,omitzero"`
	Child *childPayload `json:"child,omitzero"`
}

type forkPayload struct {
	Session string `json:"session"`
	Entry   string `json:"entry,omitzero"`
	Copied  int    `json:"copied"`
}

type childPayload struct {
	Call *string `json:"call"`
}

type movePayload struct {
	Entry *string `json:"entry"`
}

type entryPayload struct {
	ID     string    `json:"id"`
	Parent string    `json:"parent,omitzero"`
	Time   time.Time `json:"time"`
}

type itemPayload struct {
	itemPayload5
	SavedBy protocol.Role `json:"saved_by,omitzero"`
}

type itemPayload5 struct {
	itemPayload4
	Input bool `json:"input,omitzero"`
}

type itemPayload4 struct {
	itemPayload3
	KeepOutput bool `json:"keep_output,omitzero"`
}

type itemPayload3 struct {
	itemPayload2
	Blobs     []blobPayload     `json:"blobs,omitzero"`
	Artifacts []artifactPayload `json:"artifacts,omitzero"`
	Older     bool              `json:"older,omitzero"`
}

type blobPayload struct {
	Part int    `json:"part"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

type artifactPayload struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

type itemPayload2 struct {
	itemPayload1
	Answers string `json:"answers,omitzero"`
}

type itemPayload1 struct {
	entryPayload
	Item jsontext.Value `json:"item"`
}

type responsePayload struct {
	entryPayload
	Call  int          `json:"call"`
	Model string       `json:"model,omitzero"`
	Usage usagePayload `json:"usage"`
	Took  int64        `json:"took_ns"`
}

type spentPayload struct {
	entryPayload
	Model string       `json:"model,omitzero"`
	Usage usagePayload `json:"usage"`
}

type usagePayload struct {
	InputTokens         int                 `json:"input_tokens"`
	OutputTokens        int                 `json:"output_tokens"`
	TotalTokens         int                 `json:"total_tokens"`
	InputTokensDetails  inputTokensDetails  `json:"input_tokens_details"`
	OutputTokensDetails outputTokensDetails `json:"output_tokens_details"`
}

type inputTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
}

type outputTokensDetails struct {
	ReasoningTokens int `json:"reasoning_tokens"`
}

type stopPayload struct {
	entryPayload
	Pending   []pendingPayload   `json:"pending,omitzero"`
	Suspended []suspendedPayload `json:"suspended,omitzero"`
}

type endPayload struct {
	entryPayload
	Outcome Outcome `json:"outcome"`
}

type toolStartPayload struct {
	entryPayload
	Entry     string `json:"entry"`
	Arguments string `json:"arguments"`
	RunKey    string `json:"run_key"`
}

type clearingPayload struct {
	entryPayload
	Outputs []string `json:"outputs"`
}

type checkpointPayload struct {
	entryPayload
	Summary string   `json:"summary"`
	First   string   `json:"first"`
	Files   []string `json:"files,omitzero"`
	More    int      `json:"more,omitzero"`
	Before  int      `json:"before"`
	After   int      `json:"after"`
}

type pinPayload struct {
	pinPayload1
	Key     string `json:"key,omitzero"`
	Version string `json:"version,omitzero"`
}

type pinPayload1 struct {
	entryPayload
	Entry string `json:"entry"`
}

type suspendedPayload struct {
	Entry string         `json:"entry"`
	Call  jsontext.Value `json:"call"`
}

type pendingPayload struct {
	Entry string `json:"entry"`
	pendingPayload1
}

type pendingPayload1 struct {
	Call      jsontext.Value `json:"call"`
	Arguments string         `json:"arguments,omitzero"`
	Value     string         `json:"value,omitzero"`
	Always    *rulePayload   `json:"always,omitzero"`
}

type rulePayload struct {
	Tool     string        `json:"tool"`
	Argument string        `json:"argument,omitzero"`
	Values   []string      `json:"values,omitzero"`
	Effect   policy.Effect `json:"effect"`
}

func encode(kind string, payload any) (store.Record, error) {
	encoded, err := json.Marshal(payload)
	return store.Record{Kind: kind, Version: versions[kind], Payload: encoded}, err
}

func encodeNode(n node) (store.Record, error) {
	if !n.older {
		return encodeEntry(n.Entry)
	}
	if item, ok := n.Data.(Item); ok && len(item.Blobs) > 0 {
		return encodeItemOf(n.Entry, item, true)
	}
	return encode1(n.Entry)
}

func encodeItemOf(e Entry, data Item, older bool) (store.Record, error) {
	item, err := encodeItem(data.Item)
	if err != nil {
		return store.Record{}, err
	}
	blobs, err := convert(data.Blobs, "blob", func(b Blob) (blobPayload, error) { return blobPayload(b), nil })
	if err != nil {
		return store.Record{}, err
	}
	artifacts, err := convert(data.Artifacts, "artifact", func(a Artifact) (artifactPayload, error) {
		return artifactPayload{a.Name, a.Type, a.Size}, nil
	})
	if err != nil {
		return store.Record{}, err
	}
	payload := itemPayload1{entryPayload{ID: e.ID, Parent: e.Parent, Time: e.Time}, item}
	payload3 := itemPayload3{itemPayload2{payload, data.Answers}, blobs, artifacts, older}
	return encode(itemKind, itemPayload{itemPayload5{itemPayload4{payload3, data.KeepOutput}, data.Input}, data.SavedBy})
}

func encodeEntry(e Entry) (store.Record, error) {
	common := entryPayload{ID: e.ID, Parent: e.Parent, Time: e.Time}
	switch data := e.Data.(type) {
	case Item:
		return encodeItemOf(e, data, false)
	case Response:
		return encode(responseKind, responsePayload{common, data.Call, data.Model, encodeUsage(data.Usage), int64(data.Took)})
	case Usage:
		return encode(usageKind, spentPayload{common, data.Model, encodeUsage(data.Tokens)})
	case Stop:
		pending, err := convert(data.Pending, "pending call", encodePending)
		if err != nil {
			return store.Record{}, err
		}
		suspended, err := convert(data.Suspended, "suspended call", encodeSuspended)
		if err != nil {
			return store.Record{}, err
		}
		return encode(stopKind, stopPayload{common, pending, suspended})
	case Begin:
		return encode(beginKind, common)
	case End:
		return encode(endKind, endPayload{common, data.Outcome})
	case ToolStart:
		return encode(toolStartKind, toolStartPayload{common, data.Entry, string(data.Arguments), data.RunKey})
	case Clearing:
		return encode(clearingKind, clearingPayload{common, data.Outputs})
	case Checkpoint:
		return encode(checkpointKind, checkpointPayload{common, data.Summary, data.First, data.Files, data.More, data.Before, data.After})
	case Pin:
		return encode(pinKind, pinPayload{pinPayload1{common, data.Entry}, data.Key, data.Version})
	default:
		return store.Record{}, fmt.Errorf("data of type %T; want an Item, a Response, a Usage, a Stop, a Begin, an End, a ToolStart, a Clearing, a Checkpoint, or a Pin, by value", data)
	}
}

func encodeUsage(u protocol.Usage) usagePayload {
	return usagePayload{
		InputTokens:         u.InputTokens,
		OutputTokens:        u.OutputTokens,
		TotalTokens:         u.TotalTokens,
		InputTokensDetails:  inputTokensDetails(u.InputTokensDetails),
		OutputTokensDetails: outputTokensDetails(u.OutputTokensDetails),
	}
}

func encodePending(p Pending) (pendingPayload, error) {
	payload, err := encodePending1(p)
	return pendingPayload{p.Entry, payload}, err
}

func encodePending1(p Pending) (pendingPayload1, error) {
	call, err := encodeCall(p.Call)
	return pendingPayload1{call, string(p.Arguments), p.Value, (*rulePayload)(p.Always)}, err
}

func encodeSuspended(s Suspended) (suspendedPayload, error) {
	call, err := encodeCall(s.Call)
	return suspendedPayload{s.Entry, call}, err
}

func decode(stored store.Stored) (any, error) {
	version, ok := versions[stored.Kind]
	if !ok {
		return nil, fmt.Errorf("unknown kind %q", stored.Kind)
	}
	if stored.Version < 1 || stored.Version > version {
		return nil, fmt.Errorf("kind %q has version %d; want at least 1 and at most %d", stored.Kind, stored.Version, version)
	}
	content, err := decodePayload(stored)
	if err != nil {
		return nil, fmt.Errorf("kind %q: %w", stored.Kind, err)
	}
	if n, ok := content.(node); ok {
		if n.ID == "" {
			return nil, errors.New("an entry has no id")
		}
		if n.Time.IsZero() {
			return nil, fmt.Errorf("entry %q has no time", n.ID)
		}
		n.older = n.older || stored.Version == 1 && version > 1
		return n, nil
	}
	return content, nil
}

func decodePayload(stored store.Stored) (any, error) {
	switch stored.Kind {
	case itemKind:
		var p itemPayload
		var into any = &p
		switch stored.Version {
		case 1:
			into = &p.itemPayload1
		case 2:
			into = &p.itemPayload2
		case 3:
			into = &p.itemPayload3
		case 4:
			into = &p.itemPayload4
		case 5:
			into = &p.itemPayload5
		}
		if err := unmarshal(stored.Payload, into); err != nil {
			return nil, err
		}
		item, err := decodeItem(p.Item)
		if err != nil {
			return nil, err
		}
		if _, ok := item.(protocol.FunctionCallOutput); !ok {
			if p.Answers != "" {
				return nil, fmt.Errorf("an item that isn't a function call output answers entry %q", p.Answers)
			}
			if len(p.Artifacts) > 0 {
				return nil, fmt.Errorf("an item that isn't a function call output holds %d artifacts", len(p.Artifacts))
			}
			if p.KeepOutput {
				return nil, errors.New("an item that isn't a function call output is an output to keep")
			}
		}
		if p.Older && p.Answers != "" {
			return nil, fmt.Errorf("an older output answers entry %q, which its rule can't name", p.Answers)
		}
		if p.Older && len(p.Artifacts) > 0 {
			return nil, fmt.Errorf("an older output holds %d artifacts, which its version can't", len(p.Artifacts))
		}
		if p.Older && p.KeepOutput {
			return nil, errors.New("an older output is one to keep, which its version can't say")
		}
		if p.Older && p.Input {
			return nil, errors.New("an older item is an answer's input, which its version can't say")
		}
		switch p.SavedBy {
		case "":
		case protocol.RoleUser, protocol.RoleAssistant:
			if len(p.Artifacts) == 0 {
				return nil, fmt.Errorf("an item with no artifacts says that the role %q saved them", p.SavedBy)
			}
		default:
			return nil, fmt.Errorf("an item says that the role %q saved its artifacts; want %q or %q", p.SavedBy, protocol.RoleUser, protocol.RoleAssistant)
		}
		blobs, err := decodeBlobs(p.Blobs, partsOf(item))
		if err != nil {
			return nil, err
		}
		artifacts, err := convert(p.Artifacts, "artifact", artifactPayload.decode)
		if err != nil {
			return nil, err
		}
		n := p.entry(stored.Position, Item{Item: item, Answers: p.Answers, Blobs: blobs, Artifacts: artifacts, KeepOutput: p.KeepOutput, Input: p.Input, SavedBy: p.SavedBy})
		n.older = p.Older
		return n, nil
	case responseKind:
		var p responsePayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		return p.entry(stored.Position, Response{Call: p.Call, Model: p.Model, Usage: p.Usage.decode(), Took: time.Duration(p.Took)}), nil
	case usageKind:
		var p spentPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		return p.entry(stored.Position, Usage{Model: p.Model, Tokens: p.Usage.decode()}), nil
	case stopKind:
		if stored.Version == 1 {
			var p stopPayload1
			if err := unmarshal(stored.Payload, &p); err != nil {
				return nil, err
			}
			stop, err := p.decode()
			return p.entry(stored.Position, stop), err
		}
		var p stopPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		stop, err := p.decode()
		return p.entry(stored.Position, stop), err
	case beginKind:
		var p entryPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		return p.entry(stored.Position, Begin{}), nil
	case endKind:
		var p endPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		if !p.Outcome.known() {
			return nil, fmt.Errorf("unknown outcome %q", p.Outcome)
		}
		return p.entry(stored.Position, End{Outcome: p.Outcome}), nil
	case toolStartKind:
		var p toolStartPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		start, err := p.decode()
		return p.entry(stored.Position, start), err
	case clearingKind:
		var p clearingPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		clearing := Clearing{Outputs: p.Outputs}
		return p.entry(stored.Position, clearing), clearing.check()
	case checkpointKind:
		var p checkpointPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		checkpoint := Checkpoint{Summary: p.Summary, First: p.First, Files: p.Files, More: p.More, Before: p.Before, After: p.After}
		return p.entry(stored.Position, checkpoint), checkpoint.check()
	case pinKind:
		var p pinPayload
		var into any = &p
		if stored.Version == 1 {
			into = &p.pinPayload1
		}
		if err := unmarshal(stored.Payload, into); err != nil {
			return nil, err
		}
		pin := Pin{Entry: p.Entry, Key: p.Key, Version: p.Version}
		return p.entry(stored.Position, pin), pin.check()
	case moveKind:
		var p movePayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		if p.Entry == nil {
			return nil, errors.New("a move names no entry")
		}
		return move{*p.Entry}, nil
	default:
		var p headerPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		return p.decode()
	}
}

func decodeBlobs(payloads []blobPayload, parts []protocol.ContentPart) ([]Blob, error) {
	after := -1
	return convert(payloads, "blob", func(p blobPayload) (Blob, error) {
		switch {
		case p.Part <= after || p.Part >= len(parts):
			return Blob{}, fmt.Errorf("it is of part %d, after part %d of %d", p.Part, after, len(parts))
		case !emptied(parts[p.Part]):
			return Blob{}, fmt.Errorf("part %d isn't an image or an audio clip without its bytes", p.Part)
		case p.Type == "" || p.Size < 0:
			return Blob{}, fmt.Errorf("it has the type %q and the size %d", p.Type, p.Size)
		}
		after = p.Part
		return Blob(p), nil
	})
}

func (p artifactPayload) decode() (Artifact, error) {
	if p.Size < 0 {
		return Artifact{}, fmt.Errorf("it has the size %d", p.Size)
	}
	a := Artifact{Name: p.Name, Type: p.Type, Size: p.Size}
	return a, a.Validate()
}

func (p entryPayload) entry(position store.Position, data Data) node {
	return node{ID: p.ID, Parent: p.Parent, Position: position, Time: p.Time.UTC(), Data: data}
}

func (p usagePayload) decode() protocol.Usage {
	return protocol.Usage{
		InputTokens:         p.InputTokens,
		OutputTokens:        p.OutputTokens,
		TotalTokens:         p.TotalTokens,
		InputTokensDetails:  protocol.InputTokensDetails(p.InputTokensDetails),
		OutputTokensDetails: protocol.OutputTokensDetails(p.OutputTokensDetails),
	}
}

func (p toolStartPayload) decode() (ToolStart, error) {
	start := ToolStart{Entry: p.Entry, Arguments: jsontext.Value(p.Arguments), RunKey: p.RunKey}
	switch {
	case start.Entry == "":
		return ToolStart{}, errors.New("a tool start names no entry")
	case start.Arguments.Kind() != jsontext.KindBeginObject || !start.Arguments.IsValid():
		return ToolStart{}, errors.New("a tool start's arguments aren't a JSON object")
	case start.RunKey == "":
		return ToolStart{}, errors.New("a tool start has no run key")
	}
	return start, nil
}

func (p stopPayload) decode() (Stop, error) {
	listed := map[string]bool{}
	list := func(entry string) error {
		if entry == "" {
			return errors.New("it names no entry")
		}
		if listed[entry] {
			return fmt.Errorf("the stop lists entry %q twice", entry)
		}
		listed[entry] = true
		return nil
	}
	pending, err := convert(p.Pending, "pending call", func(p pendingPayload) (Pending, error) {
		pending, err := p.decode()
		if err != nil {
			return Pending{}, err
		}
		pending.Entry = p.Entry
		return pending, list(p.Entry)
	})
	if err != nil {
		return Stop{}, err
	}
	suspended, err := convert(p.Suspended, "suspended call", func(p suspendedPayload) (Suspended, error) {
		call, err := decodeCall(p.Call)
		if err != nil {
			return Suspended{}, err
		}
		return Suspended{Entry: p.Entry, Call: call}, list(p.Entry)
	})
	return Stop{Pending: pending, Suspended: suspended}, err
}

func (p pendingPayload1) decode() (Pending, error) {
	call, err := decodeCall(p.Call)
	pending := Pending{Call: call, Value: p.Value, Always: (*policy.Rule)(p.Always)}
	if p.Arguments != "" {
		pending.Arguments = jsontext.Value(p.Arguments)
	}
	return pending, err
}

func unmarshal(value jsontext.Value, into any) error {
	if kind := value.Kind(); kind != jsontext.KindBeginObject {
		return fmt.Errorf("found JSON %s; want an object", kind)
	}
	return json.Unmarshal(value, into, json.RejectUnknownMembers(true))
}

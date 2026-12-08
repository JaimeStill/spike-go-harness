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
	headerKind    = "session/header"
	itemKind      = "session/item"
	responseKind  = "session/response"
	stopKind      = "session/stop"
	beginKind     = "session/begin"
	endKind       = "session/end"
	toolStartKind = "session/tool_start"
	moveKind      = "session/move"
)

var versions = map[string]int{
	headerKind:    1,
	itemKind:      1,
	responseKind:  1,
	stopKind:      1,
	beginKind:     1,
	endKind:       1,
	toolStartKind: 1,
	moveKind:      1,
}

type header struct{ origin Origin }

type move struct{ to string }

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
	Pending   []pendingPayload `json:"pending,omitzero"`
	Suspended []jsontext.Value `json:"suspended,omitzero"`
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

type pendingPayload struct {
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

func encodeEntry(e Entry) (store.Record, error) {
	common := entryPayload{ID: e.ID, Parent: e.Parent, Time: e.Time}
	switch data := e.Data.(type) {
	case Item:
		item, err := encodeItem(data.Item)
		if err != nil {
			return store.Record{}, err
		}
		return encode(itemKind, itemPayload{common, item})
	case Response:
		return encode(responseKind, responsePayload{common, data.Call, data.Model, encodeUsage(data.Usage), int64(data.Took)})
	case Stop:
		pending, err := convert(data.Pending, "pending call", encodePending)
		if err != nil {
			return store.Record{}, err
		}
		suspended, err := convert(data.Suspended, "suspended call", encodeCall)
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
	default:
		return store.Record{}, fmt.Errorf("data of type %T; want an Item, a Response, a Stop, a Begin, an End, or a ToolStart, by value", data)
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
	call, err := encodeCall(p.Call)
	return pendingPayload{call, string(p.Arguments), p.Value, (*rulePayload)(p.Always)}, err
}

func decode(stored store.Stored) (any, error) {
	version, ok := versions[stored.Kind]
	if !ok {
		return nil, fmt.Errorf("unknown kind %q", stored.Kind)
	}
	if stored.Version != version {
		return nil, fmt.Errorf("kind %q has version %d; want %d", stored.Kind, stored.Version, version)
	}
	content, err := decodePayload(stored)
	if err != nil {
		return nil, fmt.Errorf("kind %q: %w", stored.Kind, err)
	}
	if e, ok := content.(Entry); ok {
		if e.ID == "" {
			return nil, errors.New("an entry has no id")
		}
		if e.Time.IsZero() {
			return nil, fmt.Errorf("entry %q has no time", e.ID)
		}
	}
	return content, nil
}

func decodePayload(stored store.Stored) (any, error) {
	switch stored.Kind {
	case itemKind:
		var p itemPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		item, err := decodeItem(p.Item)
		return p.entry(stored.Position, Item{Item: item}), err
	case responseKind:
		var p responsePayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		return p.entry(stored.Position, Response{Call: p.Call, Model: p.Model, Usage: p.Usage.decode(), Took: time.Duration(p.Took)}), nil
	case stopKind:
		var p stopPayload
		if err := unmarshal(stored.Payload, &p); err != nil {
			return nil, err
		}
		pending, err := convert(p.Pending, "pending call", pendingPayload.decode)
		if err != nil {
			return nil, err
		}
		suspended, err := convert(p.Suspended, "suspended call", decodeCall)
		return p.entry(stored.Position, Stop{Pending: pending, Suspended: suspended}), err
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

func (p entryPayload) entry(position store.Position, data Data) Entry {
	return Entry{ID: p.ID, Parent: p.Parent, Position: position, Time: p.Time.UTC(), Data: data}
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

func (p pendingPayload) decode() (Pending, error) {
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

package session

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/standards-lab/go-ai/protocol"
)

const (
	messageType            = "message"
	functionCallType       = "function_call"
	functionCallOutputType = "function_call_output"
	reasoningType          = "reasoning"

	inputTextType     = "input_text"
	inputImageType    = "input_image"
	inputAudioType    = "go-ai:input_audio"
	outputTextType    = "output_text"
	refusalType       = "refusal"
	reasoningTextType = "reasoning_text"
	summaryTextType   = "summary_text"
)

type messageItem struct {
	Type    string           `json:"type"`
	ID      string           `json:"id,omitzero"`
	Status  protocol.Status  `json:"status,omitzero"`
	Role    protocol.Role    `json:"role"`
	Content []jsontext.Value `json:"content,omitzero"`
}

type functionCallItem struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitzero"`
	Status    protocol.Status `json:"status,omitzero"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
}

type functionCallOutputItem struct {
	Type   string          `json:"type"`
	ID     string          `json:"id,omitzero"`
	Status protocol.Status `json:"status,omitzero"`
	CallID string          `json:"call_id"`
	Output jsontext.Value  `json:"output"`
}

type reasoningItem struct {
	Type             string           `json:"type"`
	ID               string           `json:"id,omitzero"`
	Status           protocol.Status  `json:"status,omitzero"`
	Content          []jsontext.Value `json:"content,omitzero"`
	Summary          []jsontext.Value `json:"summary,omitzero"`
	EncryptedContent string           `json:"encrypted_content,omitzero"`
}

type textPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type imagePart struct {
	Type     string               `json:"type"`
	ImageURL string               `json:"image_url"`
	Detail   protocol.ImageDetail `json:"detail,omitzero"`
}

type audioPart struct {
	Type   string               `json:"type"`
	Data   []byte               `json:"data,omitzero"`
	Format protocol.AudioFormat `json:"format"`
}

type refusalPart struct {
	Type    string `json:"type"`
	Refusal string `json:"refusal"`
}

func encodeItem(item protocol.Item) (jsontext.Value, error) {
	switch item := item.(type) {
	case protocol.Message:
		content, err := convert(item.Content, "message: content part", encodePart)
		if err != nil {
			return nil, err
		}
		return marshal(messageType, messageItem{messageType, item.ID, item.Status, item.Role, content})
	case protocol.FunctionCall:
		return encodeCall(item)
	case protocol.FunctionCallOutput:
		output, err := encodeOutput(item)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", functionCallOutputType, err)
		}
		return marshal(functionCallOutputType, functionCallOutputItem{functionCallOutputType, item.ID, item.Status, item.CallID, output})
	case protocol.Reasoning:
		content, err := convert(item.Content, "reasoning: content part", func(p protocol.ReasoningText) (jsontext.Value, error) { return encodePart(p) })
		if err != nil {
			return nil, err
		}
		summary, err := convert(item.Summary, "reasoning: summary part", func(p protocol.SummaryText) (jsontext.Value, error) {
			return marshal(summaryTextType, textPart{summaryTextType, p.Text})
		})
		if err != nil {
			return nil, err
		}
		return marshal(reasoningType, reasoningItem{reasoningType, item.ID, item.Status, content, summary, item.EncryptedContent})
	default:
		return nil, fmt.Errorf("an item of type %T, which a session can't store", item)
	}
}

func encodeCall(call protocol.FunctionCall) (jsontext.Value, error) {
	return marshal(functionCallType, functionCallItem{functionCallType, call.ID, call.Status, call.CallID, call.Name, call.Arguments})
}

func encodeOutput(item protocol.FunctionCallOutput) (jsontext.Value, error) {
	if item.Output != "" && len(item.OutputParts) > 0 {
		return nil, errors.New("it has both Output and OutputParts; want one")
	}
	if item.Output != "" || item.OutputParts == nil {
		return json.Marshal(item.Output)
	}
	parts, err := convert(item.OutputParts, "output part", encodePart)
	if err != nil {
		return nil, err
	}
	return json.Marshal(parts)
}

func encodePart(part protocol.ContentPart) (jsontext.Value, error) {
	switch part := part.(type) {
	case protocol.InputText:
		return marshal(inputTextType, textPart{inputTextType, part.Text})
	case protocol.InputImage:
		return marshal(inputImageType, imagePart{inputImageType, part.ImageURL, part.Detail})
	case protocol.InputAudio:
		return marshal(inputAudioType, audioPart{inputAudioType, part.Data, part.Format})
	case protocol.OutputText:
		return marshal(outputTextType, textPart{outputTextType, part.Text})
	case protocol.Refusal:
		return marshal(refusalType, refusalPart{refusalType, part.Refusal})
	case protocol.ReasoningText:
		return marshal(reasoningTextType, textPart{reasoningTextType, part.Text})
	default:
		return nil, fmt.Errorf("a content part of type %T, which a session can't store", part)
	}
}

func decodeItem(value jsontext.Value) (protocol.Item, error) {
	kind, err := typeOf(value)
	if err != nil {
		return nil, fmt.Errorf("an item: %w", err)
	}
	switch kind {
	case messageType:
		var p messageItem
		if err := unmarshal(value, &p); err != nil {
			return nil, err
		}
		content, err := convert(p.Content, "message: content part", decodePart)
		return protocol.Message{ID: p.ID, Status: p.Status, Role: p.Role, Content: content}, err
	case functionCallType:
		return decodeCall(value)
	case functionCallOutputType:
		var p functionCallOutputItem
		if err := unmarshal(value, &p); err != nil {
			return nil, err
		}
		item := protocol.FunctionCallOutput{ID: p.ID, Status: p.Status, CallID: p.CallID}
		var err error
		switch p.Output.Kind() {
		case jsontext.KindString:
			err = json.Unmarshal(p.Output, &item.Output)
		case jsontext.KindBeginArray:
			var parts []jsontext.Value
			if err := json.Unmarshal(p.Output, &parts); err != nil {
				return nil, err
			}
			item.OutputParts, err = convert(parts, "function_call_output: output part", decodePart)
		default:
			err = errors.New("function_call_output: its output is neither a string nor an array")
		}
		return item, err
	case reasoningType:
		var p reasoningItem
		if err := unmarshal(value, &p); err != nil {
			return nil, err
		}
		content, err := convert(p.Content, "reasoning: content part", func(v jsontext.Value) (protocol.ReasoningText, error) {
			text, err := decodeText(v, reasoningTextType)
			return protocol.ReasoningText{Text: text}, err
		})
		if err != nil {
			return nil, err
		}
		summary, err := convert(p.Summary, "reasoning: summary part", func(v jsontext.Value) (protocol.SummaryText, error) {
			text, err := decodeText(v, summaryTextType)
			return protocol.SummaryText{Text: text}, err
		})
		return protocol.Reasoning{ID: p.ID, Status: p.Status, Content: content, Summary: summary, EncryptedContent: p.EncryptedContent}, err
	default:
		return nil, fmt.Errorf("unknown item type %q", kind)
	}
}

func decodeCall(value jsontext.Value) (protocol.FunctionCall, error) {
	var p functionCallItem
	if err := unmarshalAs(functionCallType, value, &p); err != nil {
		return protocol.FunctionCall{}, err
	}
	return protocol.FunctionCall{ID: p.ID, Status: p.Status, CallID: p.CallID, Name: p.Name, Arguments: p.Arguments}, nil
}

func decodePart(value jsontext.Value) (protocol.ContentPart, error) {
	kind, err := typeOf(value)
	if err != nil {
		return nil, err
	}
	switch kind {
	case inputTextType:
		text, err := decodeText(value, kind)
		return protocol.InputText{Text: text}, err
	case inputImageType:
		var p imagePart
		err := unmarshal(value, &p)
		return protocol.InputImage{ImageURL: p.ImageURL, Detail: p.Detail}, err
	case inputAudioType:
		var p audioPart
		err := unmarshal(value, &p)
		return protocol.InputAudio{Data: p.Data, Format: p.Format}, err
	case outputTextType:
		text, err := decodeText(value, kind)
		return protocol.OutputText{Text: text}, err
	case refusalType:
		var p refusalPart
		err := unmarshal(value, &p)
		return protocol.Refusal{Refusal: p.Refusal}, err
	case reasoningTextType:
		text, err := decodeText(value, kind)
		return protocol.ReasoningText{Text: text}, err
	default:
		return nil, fmt.Errorf("unknown content part type %q", kind)
	}
}

func decodeText(value jsontext.Value, kind string) (string, error) {
	var p textPart
	err := unmarshalAs(kind, value, &p)
	return p.Text, err
}

func marshal(kind string, payload any) (jsontext.Value, error) {
	value, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", kind, err)
	}
	return value, nil
}

func unmarshalAs(want string, value jsontext.Value, into any) error {
	kind, err := typeOf(value)
	if err != nil {
		return err
	}
	if kind != want {
		return fmt.Errorf("type %q; want %q", kind, want)
	}
	return unmarshal(value, into)
}

func typeOf(value jsontext.Value) (string, error) {
	if value.Kind() != jsontext.KindBeginObject {
		return "", errors.New("it is missing or isn't an object")
	}
	var typed struct {
		Type string `json:"type"`
	}
	err := json.Unmarshal(value, &typed)
	return typed.Type, err
}

func convert[From, To any](from []From, what string, one func(From) (To, error)) ([]To, error) {
	if from == nil {
		return nil, nil
	}
	to := make([]To, len(from))
	for i, f := range from {
		var err error
		if to[i], err = one(f); err != nil {
			return nil, fmt.Errorf("%s %d: %w", what, i+1, err)
		}
	}
	return to, nil
}

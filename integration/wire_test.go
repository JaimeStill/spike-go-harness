//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

type sent struct {
	limit    int
	choice   string
	effort   string
	parallel *bool
	tools    []string
	calls    map[string]sentReasoning
	outputs  map[string]string
	reply    []byte
}

type sentReasoning struct {
	text      string
	encrypted []string
}

func read(route string, body []byte) (sent, error) {
	s := sent{calls: map[string]sentReasoning{}, outputs: map[string]string{}}
	var err error
	switch route {
	case "chat/completions":
		err = s.readCompletions(body)
	case "responses":
		err = s.readResponses(body)
	case "messages":
		err = s.readMessages(body)
	default:
		err = fmt.Errorf("unknown route %q", route)
	}
	return s, err
}

func (s *sent) readCompletions(body []byte) error {
	var w struct {
		Limit    int    `json:"max_completion_tokens"`
		Choice   string `json:"tool_choice"`
		Effort   string `json:"reasoning_effort"`
		Parallel *bool  `json:"parallel_tool_calls"`
		Tools    []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
		Messages []struct {
			Role      string         `json:"role"`
			Content   jsontext.Value `json:"content"`
			Reasoning string         `json:"reasoning_content"`
			CallID    string         `json:"tool_call_id"`
			Calls     []struct {
				ID string `json:"id"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return err
	}
	s.limit, s.choice, s.effort, s.parallel = w.Limit, w.Choice, w.Effort, w.Parallel
	for _, t := range w.Tools {
		s.tools = append(s.tools, t.Function.Name)
	}
	for _, m := range w.Messages {
		for _, c := range m.Calls {
			s.calls[c.ID] = sentReasoning{text: m.Reasoning}
		}
		if m.Role == "tool" {
			s.outputs[m.CallID] = string(m.Content)
		}
	}
	return nil
}

func (s *sent) readResponses(body []byte) error {
	var w struct {
		Limit     int    `json:"max_output_tokens"`
		Choice    string `json:"tool_choice"`
		Reasoning struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Parallel *bool `json:"parallel_tool_calls"`
		Tools    []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Input []struct {
			Type      string         `json:"type"`
			Role      string         `json:"role"`
			CallID    string         `json:"call_id"`
			Output    jsontext.Value `json:"output"`
			Encrypted string         `json:"encrypted_content"`
			Content   []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"input"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return err
	}
	s.limit, s.choice, s.effort, s.parallel = w.Limit, w.Choice, w.Reasoning.Effort, w.Parallel
	for _, t := range w.Tools {
		s.tools = append(s.tools, t.Name)
	}
	var reasoning sentReasoning
	previous := ""
	for _, item := range w.Input {
		if item.Type == "reasoning" && previous != "reasoning" || item.Role == "user" {
			reasoning = sentReasoning{}
		}
		previous = item.Type
		switch item.Type {
		case "reasoning":
			if item.Encrypted != "" {
				reasoning.encrypted = append(reasoning.encrypted, item.Encrypted)
			}
			for _, p := range item.Content {
				reasoning.text += p.Text
			}
		case "function_call":
			s.calls[item.CallID] = reasoning
		case "function_call_output":
			s.outputs[item.CallID] = string(item.Output)
			reasoning = sentReasoning{}
		}
	}
	return nil
}

func (s *sent) readMessages(body []byte) error {
	var w struct {
		Limit  int `json:"max_tokens"`
		Choice struct {
			Type            string `json:"type"`
			DisableParallel bool   `json:"disable_parallel_tool_use"`
		} `json:"tool_choice"`
		Output struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Messages []struct {
			Content []struct {
				Type      string         `json:"type"`
				Thinking  string         `json:"thinking"`
				ID        string         `json:"id"`
				ToolUseID string         `json:"tool_use_id"`
				Content   jsontext.Value `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return err
	}
	s.limit, s.choice, s.effort, s.parallel = w.Limit, w.Choice.Type, w.Output.Effort, new(!w.Choice.DisableParallel)
	if s.choice == "any" {
		s.choice = "required"
	}
	for _, t := range w.Tools {
		s.tools = append(s.tools, t.Name)
	}
	for _, m := range w.Messages {
		var reasoning sentReasoning
		for _, b := range m.Content {
			switch b.Type {
			case "thinking":
				reasoning.text += b.Thinking
			case "tool_use":
				s.calls[b.ID] = reasoning
			case "tool_result":
				s.outputs[b.ToolUseID] = string(b.Content)
			}
		}
	}
	return nil
}

func returnedEncrypted(reply []byte) (map[string]bool, error) {
	type item struct {
		Type      string `json:"type"`
		Encrypted string `json:"encrypted_content"`
	}
	found := map[string]bool{}
	for line := range bytes.Lines(reply) {
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok || bytes.Contains(data, []byte("[DONE]")) {
			continue
		}
		var e struct {
			Item     item `json:"item"`
			Response struct {
				Output []item `json:"output"`
			} `json:"response"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return nil, err
		}
		for _, it := range append(e.Response.Output, e.Item) {
			if it.Type == "reasoning" && it.Encrypted != "" {
				found[it.Encrypted] = true
			}
		}
	}
	return found, nil
}

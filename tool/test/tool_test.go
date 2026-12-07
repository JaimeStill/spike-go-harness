package tool_test

import (
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/tool"
)

func TestListIsASourceOfItsToolsInOrder(t *testing.T) {
	var source tool.Source = tool.List{{Name: "read"}, {Name: "edit"}, {Name: "browse"}}
	tools, err := source.Tools(t.Context())
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	var names []string
	for _, offered := range tools {
		names = append(names, offered.Name)
	}
	if want := []string{"read", "edit", "browse"}; !slices.Equal(names, want) {
		t.Errorf("Tools returned %q, want %q", names, want)
	}
}

func TestTextIsOneTextPart(t *testing.T) {
	got := tool.Text("two\nlines").Parts
	want := []protocol.ContentPart{protocol.InputText{Text: "two\nlines"}}
	if !slices.Equal(got, want) {
		t.Errorf("Text's parts are %#v, want %#v", got, want)
	}
}

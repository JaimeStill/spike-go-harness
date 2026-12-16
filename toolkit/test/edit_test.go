package toolkit_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

func TestTheModelRestoresAPersonsEditAndSavesItAsTheEditsCallDoes(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("talk.md"), "one")
	f.answer(t, nil, step{"save_artifact", args{"path": "talk.md", "media_type": deck}})
	saved, err := artifact.SaveEdit(t.Context(), f.session, artifact.Types{}, session.Artifacts(f.session.Branch())[0], []byte("edited"))
	if err != nil {
		t.Fatal(err)
	}
	var given args
	made := saved.Entries[0].Data.(session.Item).Item.(protocol.FunctionCall)
	if err := json.Unmarshal([]byte(made.Arguments), &given); err != nil {
		t.Fatal(err)
	}
	f.gives(t, []step{{"restore_artifact", args{"name": "talk.md"}}, {made.Name, given}},
		"restored version 2 of 2 to talk.md, 6 bytes, replacing the file that was there",
		"[artifact talk.md saved as version 3, "+deck+", 6 bytes]")
	holds(t, f.path("talk.md"), "edited")
}

func TestEachArtifactToolsDescriptionIsUnderTheLimit(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	f.registers(t, webTypes(t, cdnjs)...)
	for _, declared := range f.tools {
		if n := len(declared.Description); n == 0 || n >= 1024 {
			t.Errorf("%s's description has %d bytes, want 1 to 1023", declared.Name, n)
		}
	}
}

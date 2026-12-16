package artifact_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

type desk struct {
	*session.Session
	sessions session.Sessions
	blobs    *storetest.LossyBlobs
}

func sitDown(t *testing.T) desk {
	t.Helper()
	d := desk{blobs: &storetest.LossyBlobs{Blobs: &memory.Blobs{}}}
	d.sessions = session.Sessions{Streams: &memory.Streams{}, Blobs: d.blobs, ScratchDir: t.TempDir()}
	created, err := d.sessions.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d.Session = created
	return d
}

func (d desk) add(t *testing.T, data ...session.Data) []session.Entry {
	t.Helper()
	entries, err := d.Append(t.Context(), data...)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func (d desk) reopened(t *testing.T) desk {
	t.Helper()
	again, err := d.sessions.Open(t.Context(), d.ID())
	if err != nil {
		t.Fatal(err)
	}
	d.Session = again
	return d
}

func (d desk) toolSaves(t *testing.T, name, media, data string) session.ArtifactVersion {
	t.Helper()
	called := d.add(t, session.Item{Item: protocol.FunctionCall{CallID: "c1", Name: "save_artifact", Arguments: `{"path":"x"}`}})
	d.add(t, session.Item{
		Item: protocol.FunctionCallOutput{CallID: "c1", Output: "saved"}, Answers: called[0].ID,
		Artifacts: []session.Artifact{{Name: name, Type: media, Data: []byte(data)}},
	})
	return d.newest(t)
}

func (d desk) newest(t *testing.T) session.ArtifactVersion {
	t.Helper()
	held := session.Artifacts(d.Branch())
	if len(held) == 0 {
		t.Fatal("the branch holds no artifact")
	}
	return held[len(held)-1]
}

func (d desk) lists(t *testing.T, want ...string) {
	t.Helper()
	var held []string
	for _, v := range session.Artifacts(d.Branch()) {
		body, err := d.OpenArtifact(t.Context(), v.Entry, v.Index)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(body)
		if err := errors.Join(err, body.Close()); err != nil {
			t.Fatal(err)
		}
		held = append(held, fmt.Sprintf("%s %d, %s, %s: %s", v.Name, v.Version, v.Type, v.SavedBy, data))
	}
	if !slices.Equal(held, want) {
		t.Errorf("the session holds %q, want %q", held, want)
	}
}

func (d desk) unchangedBy(t *testing.T, act func()) {
	t.Helper()
	at, last, keys := d.Position(), d.Branch(), d.blobs.Keys()
	act()
	again := d.reopened(t)
	if d.Position() != at || again.Position() != at || len(again.Branch()) != len(last) || d.blobs.Keys() != keys {
		t.Errorf("the session went from %d to %d, %d stored, and %d blobs to %d, want nothing stored", at, d.Position(), again.Position(), keys, d.blobs.Keys())
	}
}

func says(said string, after error) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, after) || !strings.Contains(err.Error(), said) {
			t.Errorf("error = %v, want one matching %q that says %q", err, after, said)
		}
		for _, other := range []error{artifact.ErrBusy, artifact.ErrNotOnBranch, artifact.ErrInvalidName, artifact.ErrNameTaken, store.ErrConflict} {
			if other != after && errors.Is(err, other) {
				t.Errorf("error %v matches %q too", err, other)
			}
		}
		if stale, ok := errors.AsType[*artifact.StaleError](err); ok {
			t.Errorf("error %v is stale too, newest %+v", err, stale.Newest)
		}
		if refused, ok := errors.AsType[*artifact.RefusedError](err); ok && !errors.Is(refused, after) {
			t.Errorf("error %v is the check's refusal too, %v", err, refused.Err)
		}
	}
}

func refusedAsDeck(t *testing.T, err error) {
	t.Helper()
	says("refused it as "+deck+": it has no title", errNoTitle)(t, err)
	if refused, ok := errors.AsType[*artifact.RefusedError](err); !ok || refused.Media != deck || !errors.Is(refused.Err, errNoTitle) {
		t.Errorf("error = %v, want the refusal of %s's check", err, deck)
	}
}

func outputText(t *testing.T, e session.Entry) string {
	t.Helper()
	out, ok := e.Data.(session.Item).Item.(protocol.FunctionCallOutput)
	if !ok || len(out.OutputParts) != 1 {
		t.Fatalf("the entry holds %+v, want an output of one part", e.Data)
	}
	return out.OutputParts[0].(protocol.InputText).Text
}

var errNoTitle = errors.New("it has no title")

func deckTypes(t *testing.T) artifact.Types {
	t.Helper()
	return list(t, artifact.Type{Media: deck, Suffix: ".slides.md", Check: func(data []byte) (string, error) {
		if !bytes.HasPrefix(data, []byte("# ")) {
			return "", errNoTitle
		}
		if bytes.Contains(data, []byte("wide")) {
			return "Slide 1 is wide.", nil
		}
		return "", nil
	}})
}

func TestAnEditIsTheNextVersionSavedByThePerson(t *testing.T) {
	d := sitDown(t)
	first := d.toolSaves(t, "talk.slides.md", "text/markdown; charset=utf-8", "# one")
	media := "text/markdown; charset=utf-8; variant=slides"
	saved, err := artifact.SaveEdit(t.Context(), d.Session, deckTypes(t), first, []byte("# wide and secret"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Note != "Slide 1 is wide." || saved.Version != d.newest(t) || saved.Version.SavedBy != protocol.RoleUser {
		t.Errorf("SaveEdit = %+v, want the check's note and the version that the session lists, %+v", saved, d.newest(t))
	}
	again, err := artifact.SaveEdit(t.Context(), d.Session, deckTypes(t), saved.Version, []byte("# wide and secret"))
	if err != nil {
		t.Fatal(err)
	}
	d.reopened(t).lists(t, "talk.slides.md 1, text/markdown; charset=utf-8, assistant: # one",
		"talk.slides.md 2, "+media+", user: # wide and secret", "talk.slides.md 3, "+media+", user: # wide and secret")

	branch := d.Branch()
	if len(saved.Entries) != 2 || saved.Entries[1].ID != branch[3].ID || saved.Entries[0].ID != branch[2].ID {
		t.Fatalf("SaveEdit returned the entries %+v, want the two the branch holds", saved.Entries)
	}
	call := branch[2].Data.(session.Item).Item.(protocol.FunctionCall)
	var given map[string]string
	if err := json.Unmarshal([]byte(call.Arguments), &given); err != nil {
		t.Fatal(err)
	}
	if call.Name != "save_artifact" || given["path"] != "talk.slides.md" || given["media_type"] != media {
		t.Errorf("the call is %+v, want save_artifact's of the file", call)
	}
	out := branch[3].Data.(session.Item)
	if out.Item.(protocol.FunctionCallOutput).CallID != call.CallID || out.Answers != "" {
		t.Errorf("the output is %+v, want one of the call %s that names no entry", out, call.CallID)
	}
	if next := again.Entries[0].Data.(session.Item).Item.(protocol.FunctionCall).CallID; next == call.CallID {
		t.Errorf("two edits have the call id %s", next)
	}
	told := outputText(t, branch[3])
	if !strings.Contains(told, "\n"+saved.Version.Line()+"\n") || strings.Contains(told, "secret") || strings.Contains(told, saved.Note) {
		t.Errorf("the model is told %q, want the version's line and neither the text nor the note", told)
	}
}

func TestACopyIsTheFirstVersionOfANewName(t *testing.T) {
	d := sitDown(t)
	first := d.toolSaves(t, "notes.md", "text/markdown", "# wide")
	d.toolSaves(t, "notes.md", "text/markdown", "# two")
	saved, err := artifact.SaveCopy(t.Context(), d.Session, deckTypes(t), first, "talk.slides.md")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Note != "Slide 1 is wide." || saved.Version != d.newest(t) {
		t.Errorf("SaveCopy = %+v, want the check's note and the version that the session lists, %+v", saved, d.newest(t))
	}
	d.reopened(t).lists(t, "notes.md 1, text/markdown, assistant: # wide", "notes.md 2, text/markdown, assistant: # two",
		"talk.slides.md 1, "+deck+", user: # wide")
	told := outputText(t, saved.Entries[1])
	if !strings.Contains(told, "\n"+saved.Version.Line()+"\n") || strings.Contains(told, saved.Note) {
		t.Errorf("the model is told %q, want the version's line and not the note", told)
	}
}

func TestARefusedEditStoresNothing(t *testing.T) {
	for name, c := range map[string]struct {
		from  func(v session.ArtifactVersion) session.ArtifactVersion
		data  string
		check func(t *testing.T, err error)
	}{
		"a name the branch lacks": {
			func(v session.ArtifactVersion) session.ArtifactVersion { v.Name = "other.md"; return v }, "# two",
			says(`artifact: saving an edit of "other.md": the current branch doesn't hold it`, artifact.ErrNotOnBranch),
		},
		"a file its type refuses": {
			func(v session.ArtifactVersion) session.ArtifactVersion { return v }, "two",
			refusedAsDeck,
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			v := d.toolSaves(t, "a.slides.md", deck, "# one")
			d.unchangedBy(t, func() {
				saved, err := artifact.SaveEdit(t.Context(), d.Session, deckTypes(t), c.from(v), []byte(c.data))
				if err == nil || saved.Entries != nil {
					t.Fatalf("SaveEdit = %+v, %v, want an error alone", saved, err)
				}
				c.check(t, err)
			})
		})
	}
}

func TestAnEditOfAnOlderVersionIsRefusedWithTheNewest(t *testing.T) {
	d := sitDown(t)
	first := d.toolSaves(t, "a.md", "text/markdown", "one")
	second := d.toolSaves(t, "a.md", "text/markdown", "two")
	d.toolSaves(t, "b.md", "text/markdown", "other")
	var stale *artifact.StaleError
	d.unchangedBy(t, func() {
		_, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, first, []byte("mine"))
		if !errors.As(err, &stale) || stale.Newest != second {
			t.Fatalf("error = %v, want a stale one with %+v", err, second)
		}
	})
	if _, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, stale.Newest, []byte("mine")); err != nil {
		t.Fatal(err)
	}
	d.lists(t, "a.md 1, text/markdown, assistant: one", "a.md 2, text/markdown, assistant: two",
		"b.md 1, text/markdown, assistant: other", "a.md 3, text/markdown, user: mine")
}

func TestABranchThatReusesANumberHasAnotherVersion(t *testing.T) {
	d := sitDown(t)
	first := d.toolSaves(t, "a.md", "text/markdown", "one")
	there := d.toolSaves(t, "a.md", "text/markdown", "there")
	if err := d.Move(t.Context(), first.Entry); err != nil {
		t.Fatal(err)
	}
	here := d.toolSaves(t, "a.md", "text/markdown", "here!")
	if there.Version != here.Version || there.Size != here.Size {
		t.Fatalf("the branches hold %+v and %+v, want two alike but for their entries", there, here)
	}
	d.unchangedBy(t, func() {
		_, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, there, []byte("mine"))
		if stale, ok := errors.AsType[*artifact.StaleError](err); !ok || stale.Newest != here {
			t.Errorf("an edit from the other branch: error = %v, want a stale one with %+v", err, here)
		}
		_, err = artifact.SaveCopy(t.Context(), d.Session, artifact.Types{}, there, "b.md")
		says(`copying "a.md" to "b.md"`, artifact.ErrNotOnBranch)(t, err)
	})
	if _, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, here, []byte("mine")); err != nil {
		t.Error(err)
	}
}

func TestARefusedCopyStoresNothing(t *testing.T) {
	for name, c := range map[string]struct {
		to    string
		check func(t *testing.T, err error)
	}{
		"its own name":            {"a.slides.md", says("has an artifact of the new name", artifact.ErrNameTaken)},
		"another artifact's name": {"b.md", says("has an artifact of the new name", artifact.ErrNameTaken)},
		"a path":                  {"x/c.md", says(`the name "x/c.md" isn't a plain file name`, artifact.ErrInvalidName)},
		"no name":                 {"", says(`the name "" isn't a plain file name`, artifact.ErrInvalidName)},
		"a file its type refuses": {"c.slides.md", refusedAsDeck},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			d.toolSaves(t, "a.slides.md", deck, "# one")
			d.toolSaves(t, "b.md", "text/markdown", "plain")
			from := d.newest(t)
			if c.to == "a.slides.md" {
				from = session.Artifacts(d.Branch())[0]
			}
			d.unchangedBy(t, func() {
				_, err := artifact.SaveCopy(t.Context(), d.Session, deckTypes(t), from, c.to)
				c.check(t, err)
			})
		})
	}
}

func TestACopyOfMissingBytesStoresNothing(t *testing.T) {
	d := sitDown(t)
	v := d.toolSaves(t, "a.md", "text/markdown", "lost one")
	d.unchangedBy(t, func() {
		_, err := artifact.SaveCopy(t.Context(), d.Session, artifact.Types{}, v, "b.md")
		says("bytes are missing", session.ErrMissingBytes)(t, err)
	})
}

func TestNothingIsSavedWhileAnAnswerIsUnfinishedOrACallIsOpen(t *testing.T) {
	asks := protocol.FunctionCall{CallID: "c9", Name: "ask", Arguments: `{}`}
	for name, leave := range map[string]func(t *testing.T, d desk){
		"an unfinished answer": func(t *testing.T, d desk) { d.add(t, session.Begin{}) },
		"a call that waits": func(t *testing.T, d desk) {
			d.add(t, session.Begin{})
			called := d.add(t, session.Item{Item: asks})
			d.add(t, session.Stop{Suspended: []session.Suspended{{Entry: called[0].ID, Call: asks}}}, session.End{Outcome: session.Stopped})
		},
		"a call that never started": func(t *testing.T, d desk) {
			d.add(t, session.Begin{})
			d.add(t, session.Item{Item: asks}, session.End{Outcome: session.Failed})
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			v := d.toolSaves(t, "a.md", "text/markdown", "one")
			leave(t, d)
			d.unchangedBy(t, func() {
				_, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, v, []byte("two"))
				says("an answer is unfinished", artifact.ErrBusy)(t, err)
				_, err = artifact.SaveCopy(t.Context(), d.Session, artifact.Types{}, v, "b.md")
				says("an answer is unfinished", artifact.ErrBusy)(t, err)
			})
		})
	}
}

func TestAPanickingCheckIsTheCallersAndStoresNothing(t *testing.T) {
	d := sitDown(t)
	v := d.toolSaves(t, "a.x", "text/x", "one")
	breaks := list(t, artifact.Type{Media: "text/x", Check: func([]byte) (string, error) { panic("the check broke") }})
	for name, save := range map[string]func() error{
		"an edit": func() error {
			_, err := artifact.SaveEdit(t.Context(), d.Session, breaks, v, []byte("two"))
			return err
		},
		"a copy": func() error {
			_, err := artifact.SaveCopy(t.Context(), d.Session, breaks, v, "b.x")
			return err
		},
	} {
		d.unchangedBy(t, func() {
			defer func() {
				if got := recover(); got != "the check broke" {
					t.Errorf("%s ended with the panic %v, want the check's", name, got)
				}
			}()
			t.Errorf("%s returned %v, want the check's panic", name, save())
		})
	}
	if _, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, v, []byte("two")); err != nil {
		t.Errorf("an edit after the panics: %v", err)
	}
}

func TestOfTwoSavesAtOnceOneIsStored(t *testing.T) {
	for name, c := range map[string]struct {
		save    func(d desk, types artifact.Types, v session.ArtifactVersion, data string) error
		refused func(err error) bool
		want    string
	}{
		"edits": {
			func(d desk, types artifact.Types, v session.ArtifactVersion, data string) error {
				_, err := artifact.SaveEdit(t.Context(), d.Session, types, v, []byte(data))
				return err
			},
			func(err error) bool {
				stale, ok := errors.AsType[*artifact.StaleError](err)
				return ok && stale.Newest.Version == 2 && stale.Newest.SavedBy == protocol.RoleUser
			},
			"a.x 2",
		},
		"copies to one name": {
			func(d desk, types artifact.Types, v session.ArtifactVersion, _ string) error {
				_, err := artifact.SaveCopy(t.Context(), d.Session, types, v, "b.x")
				return err
			},
			func(err error) bool { return errors.Is(err, artifact.ErrNameTaken) },
			"b.x 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			v := d.toolSaves(t, "a.x", "text/x", "one")
			var meet sync.WaitGroup
			meet.Add(2)
			types := list(t, artifact.Type{Media: "text/x", Check: func([]byte) (string, error) {
				meet.Done()
				meet.Wait()
				return "", nil
			}})
			var errs [2]error
			var saves sync.WaitGroup
			for i := range errs {
				saves.Go(func() { errs[i] = c.save(d, types, v, fmt.Sprint("mine ", i)) })
			}
			saves.Wait()
			if errs[0] != nil {
				errs[0], errs[1] = errs[1], errs[0]
			}
			if errs[0] != nil || !c.refused(errs[1]) {
				t.Errorf("the saves ended with %v and %v, want one stored and the other refused", errs[0], errs[1])
			}
			held := session.Artifacts(d.reopened(t).Branch())
			if len(held) != 2 || fmt.Sprintf("%s %d", held[1].Name, held[1].Version) != c.want || d.blobs.Keys() != 2 {
				t.Errorf("the session holds %+v and %d blobs, want one version more, %s", held, d.blobs.Keys(), c.want)
			}
		})
	}
}

func TestAnEditIsStoredAfterAnotherChangeOfTheSession(t *testing.T) {
	d := sitDown(t)
	v := d.toolSaves(t, "a.x", "text/x", "one")
	checks := 0
	types := list(t, artifact.Type{Media: "text/x", Check: func([]byte) (string, error) {
		if checks++; checks == 1 {
			d.add(t, session.Usage{Model: "m"})
		}
		return "", nil
	}})
	if _, err := artifact.SaveEdit(t.Context(), d.Session, types, v, []byte("two")); err != nil || checks != 2 {
		t.Errorf("the edit ended with %v after %d checks, want it stored after the second", err, checks)
	}
	d.lists(t, "a.x 1, text/x, assistant: one", "a.x 2, text/x, user: two")
}

func TestAStaleSessionStoresNoEdit(t *testing.T) {
	d := sitDown(t)
	v := d.toolSaves(t, "a.md", "text/markdown", "one")
	other := d.reopened(t)
	if _, err := artifact.SaveEdit(t.Context(), other.Session, artifact.Types{}, v, []byte("theirs")); err != nil {
		t.Fatal(err)
	}
	_, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, v, []byte("mine"))
	says("saving an edit", store.ErrConflict)(t, err)
	d.reopened(t).lists(t, "a.md 1, text/markdown, assistant: one", "a.md 2, text/markdown, user: theirs")
}

func TestASavedEditOutlivesACrashAndAFork(t *testing.T) {
	d := sitDown(t)
	v := d.toolSaves(t, "a.md", "text/markdown", "one")
	saved, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, v, []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	again := d.reopened(t)
	forked, err := d.Fork(t.Context(), d.sessions, saved.Version.Entry)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]*session.Session{"the session": again.Session, "the fork": forked} {
		on := desk{s, d.sessions, d.blobs}
		on.lists(t, "a.md 1, text/markdown, assistant: one", "a.md 2, text/markdown, user: two")
		if s.Unfinished() || len(s.Unanswered()) != 0 {
			t.Errorf("%s is unfinished, %v, with the calls %+v open, want neither", name, s.Unfinished(), s.Unanswered())
		}
		if _, err := artifact.SaveEdit(t.Context(), s, artifact.Types{}, on.newest(t), []byte("three")); err != nil {
			t.Errorf("%s takes no further edit: %v", name, err)
		}
	}
}

func TestCompactionKeepsTheOutputOfAnEdit(t *testing.T) {
	d := sitDown(t)
	long := strings.Repeat("long ", 500)
	called := d.add(t, session.Item{Item: protocol.FunctionCall{CallID: "c0", Name: "read", Arguments: `{}`}})
	read := d.add(t, session.Item{Item: protocol.FunctionCallOutput{CallID: "c0", Output: long}, Answers: called[0].ID})
	v := d.toolSaves(t, "a.md", "text/markdown", "one")
	saved, err := artifact.SaveEdit(t.Context(), d.Session, artifact.Types{}, v, []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	d.add(t, session.Item{Item: protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: "Done."}}}},
		session.Item{Item: protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: long}}}})
	clearing, ok := compact.Settings{Window: 1000, Reserve: 1, Keep: 1}.ClearingUnread(d.Branch())
	if !ok || !slices.Contains(clearing.Outputs, read[0].ID) || slices.Contains(clearing.Outputs, saved.Version.Entry) {
		t.Errorf("the clearing names %q, want the read, %s, and not the edit, %s", clearing.Outputs, read[0].ID, saved.Version.Entry)
	}
}

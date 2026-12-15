package skill

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/filetext"
)

var (
	// ErrUnknown is matched by Answer.Choose's error for a name that isn't one skill's: no source lists it, or it
	// is bare and several skills that a person may run have it, and the error then gives the full name of each.
	ErrUnknown = errors.New("the name isn't one skill's")
	// ErrModelOnly is matched by Answer.Choose's error for a skill whose Meta.ModelOnly says that no person may
	// run it, and for a bare name that only such skills have.
	ErrModelOnly = errors.New("no person may run the skill")
	// ErrDenied is matched by Answer.Choose's error for a skill that the policy denies.
	ErrDenied = errors.New("the policy denies it")
	// ErrUnavailable is matched by Answer.Choose's error for a skill that can't be had now: its source can't
	// list its skills, open this one, or read it in time, or no source lists a bare name while one is down.
	ErrUnavailable = errors.New("the skill is unavailable now")
)

type failure struct {
	kind error
	text string
}

func (f failure) Error() string { return f.text }

func (f failure) Unwrap() error { return f.kind }

// Choose returns what to store for m, a person's message, when the person chose the skill called name for it,
// such as with a command. Its Items are m, a call of skill_load, and the call's output, with skill_load's pin.
// Choose stores nothing itself. The host gives the result in one of two ways, and either stores all of it in one
// append:
//
//   - For a message that starts an answer, as agent.Answer's Input and Pins. The host makes the Answer, calls
//     Choose, and then runs the agent.
//   - For a message sent as an answer runs, as what the host's own hook.Hooks.BeforeModel returns. The hook calls
//     Choose, with its ctx, on the Answer that the running agent has. An error that the hook returns ends the
//     answer, so the host handles one of Choose's there and returns none.
//
// To give several results at once the host joins their Items, and adds to each Pin's Item the number of items
// ahead of its own result's.
//
// The name is as skill_load takes it, a full name or a bare one that one skill has, and a source that failed is
// tried again as it is there. Skills whose Meta.PeopleOnly is set are found too, and a bare name is looked up
// among the skills that a person may run. The policy is asked as it is for the model's load, under the skill's
// full name and before the skill is read. An ask counts as an allow, since a person chose the skill.
//
// The message is m as given, its images and clips included, and nothing of it is put in the skill's text. It has
// the user role and at least one part, and is one that go-ai can send, or it is an error. The text of a part may
// be empty, such as for a command with nothing after it, though an endpoint may refuse a message with no text.
//
// The call's id starts with "choice_", and no session.ToolStart is stored. The output is what skill_load returns,
// after a line that tells the model that the person chose the skill and that it made no call itself. When the
// branch has another version loaded, the line also says that this text replaces it, and the pin takes the place
// of the earlier one. When the branch has this version loaded, the output is skill_load's short note, there are
// no Pins, and the pin in force stays. When the skill's text after its frontmatter has $ARGUMENTS, which is sent
// as written, one more line says that it means the person's message, ahead of the text or the note. For a note
// whose skill can't be read now, the output that loaded it is searched in its place. $ARGUMENTS[0], $1, and the
// like get no such line. Given as agent.Answer's Input, the call and the output have
// session.Item's Input, as the message does.
//
// The result goes by the session's branch as Choose finds it, so the host gives it before the branch has more.
// Until it is stored, calling Choose again is safe and loads the skill again, such as after a run that failed
// first or for an answer made anew. Once it is stored, the host runs again without it, as agent.Answer's Input
// says. Two choices of one skill that are given together each hold its text, and the later one's pin is in force.
//
// The BeforeModel of this Answer's Hooks doesn't check or load again a skill at the version that Choose found,
// even one that changed since. It still loads again the others that changed, when the message is the answer's
// Input.
//
// Each error leaves nothing to store or send. It matches one of ErrUnknown, ErrModelOnly, ErrDenied, and
// ErrUnavailable, or none of them when m can't be sent, when the policy fails, or when ctx is done, whose cause it
// then matches. Choose is safe for concurrent use.
func (a *Answer) Choose(ctx context.Context, name string, m protocol.Message) (hook.Added, error) {
	added, err := a.answering.choose(ctx, name, m)
	if err != nil {
		return hook.Added{}, fmt.Errorf("skill: choose %q: %w", name, err)
	}
	return added, nil
}

func (a *answering) choose(ctx context.Context, name string, m protocol.Message) (hook.Added, error) {
	if err := sendable(m); err != nil {
		return hook.Added{}, fmt.Errorf("the person's message: %w", err)
	}
	full, err := a.fullName(ctx, name, forPerson)
	if err != nil {
		return hook.Added{}, err
	}
	arguments, err := json.Marshal(loadArguments{Name: full})
	if err != nil {
		return hook.Added{}, err
	}
	denied, err := a.denies(ctx, arguments)
	if err != nil {
		return hook.Added{}, err
	}
	if denied {
		return hook.Added{}, ErrDenied
	}
	k, err := a.resolve(ctx, full, forPerson)
	if err != nil {
		return hook.Added{}, err
	}
	_, replaces := a.pin(full)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l, err := a.load(ctx, k)
	explained := ""
	if err == nil {
		explained, err = a.explainArguments(ctx, k, l)
	}
	if ctx.Err() != nil {
		return hook.Added{}, context.Cause(ctx)
	}
	if err != nil {
		return hook.Added{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	a.chose(full, l.version)
	return l.chosen(m, full, string(arguments), explained, replaces), nil
}

func sendable(m protocol.Message) error {
	if m.Role != protocol.RoleUser {
		return fmt.Errorf("its role is %q, not %q", m.Role, protocol.RoleUser)
	}
	return (&protocol.Request{Model: "any", Input: []protocol.Item{m}}).Validate()
}

func (l loading) chosen(m protocol.Message, full, arguments, explained string, replaces bool) hook.Added {
	line := fmt.Sprintf("The person chose the skill %s for their message just before this, so it was loaded for you: you didn't call %s yourself.",
		full, loadToolName)
	if replaces && !l.held {
		line += " " + replacesEarlier
	}
	call, output := loadItems("choice_", arguments, filetext.Join(line, explained, l.text))
	added := hook.Added{Items: []protocol.Item{m, call, output}}
	if !l.held {
		added.Pins = []hook.Pin{{Item: 1, Key: pinPrefix + full, Version: l.version}}
	}
	return added
}

func loadItems(prefix, arguments, text string) (protocol.FunctionCall, protocol.FunctionCallOutput) {
	id := prefix + rand.Text()
	return protocol.FunctionCall{CallID: id, Name: loadToolName, Arguments: arguments},
		protocol.FunctionCallOutput{CallID: id, OutputParts: []protocol.ContentPart{protocol.InputText{Text: text}}}
}

func (a *answering) chose(full, version string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.choices[full] = version
}

func (a *answering) choseAt(full, version string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	chosen, ok := a.choices[full]
	return ok && chosen == version
}

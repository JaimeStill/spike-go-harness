package skill

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"slices"
	"sync"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
)

type reloading struct {
	known
	arguments string
	loaded    string
	version   string
	text      string
}

func (a *answering) reload(ctx context.Context, call int, _ *protocol.Request) (hook.Added, error) {
	if call != 1 {
		return hook.Added{}, nil
	}
	branch := a.session.Branch()
	if !personSpoke(branch) {
		return hook.Added{}, nil
	}
	checking, err := a.toCheck(ctx, session.Keyed(branch))
	if err != nil {
		return hook.Added{}, fmt.Errorf("skill: reload what changed: %w", err)
	}
	var wg sync.WaitGroup
	for i := range checking {
		wg.Go(func() { a.library.again(ctx, &checking[i]) })
	}
	wg.Wait()
	if ctx.Err() != nil {
		return hook.Added{}, fmt.Errorf("skill: reload what changed: %w", context.Cause(ctx))
	}
	return added(slices.DeleteFunc(checking, func(r reloading) bool { return r.text == "" })), nil
}

func personSpoke(branch []session.Entry) bool {
	for _, e := range slices.Backward(branch) {
		switch data := e.Data.(type) {
		case session.Response:
			return false
		case session.Item:
			if message, ok := data.Item.(protocol.Message); ok && data.Input && message.Role == protocol.RoleUser {
				return true
			}
		}
	}
	return false
}

func (a *answering) toCheck(ctx context.Context, pins map[string]session.Pin) ([]reloading, error) {
	var checking []reloading
	for _, k := range a.now().skills {
		pin, loaded := pins[pinPrefix+k.full()]
		if !loaded || k.version != "" && k.version == pin.Version {
			continue
		}
		arguments, err := json.Marshal(loadArguments{Name: k.full()})
		if err != nil {
			return nil, err
		}
		denied, err := a.denies(ctx, arguments)
		if err != nil {
			return nil, err
		}
		if !denied {
			checking = append(checking, reloading{known: k, arguments: string(arguments), loaded: pin.Version})
		}
	}
	return checking, nil
}

func (a *answering) denies(ctx context.Context, arguments []byte) (bool, error) {
	if a.policy == nil {
		return false, nil
	}
	effect, err := a.policy.Decide(ctx, policy.Call{Tool: loadToolName, Key: nameKey, Arguments: arguments, Facts: loadFacts})
	if err != nil {
		return false, fmt.Errorf("policy: %w", err)
	}
	if !effect.Valid() {
		return false, fmt.Errorf("policy: effect %q, not allow, deny, or ask", effect)
	}
	return effect == policy.Deny, nil
}

func (l *Library) again(ctx context.Context, r *reloading) {
	reading, cancel := context.WithCancel(ctx)
	defer cancel()
	o, changed, err := l.changed(reading, r.known, r.loaded)
	if err == nil && changed {
		r.version = o.version
		r.text, err = l.instructions(reading, r.known, o)
	}
	if err != nil && ctx.Err() == nil {
		l.tell(ctx, r.known, fmt.Errorf("check the loaded skill for a change and load it again: %w", err))
	}
}

func added(changed []reloading) hook.Added {
	var calls, outputs []protocol.Item
	var pins []hook.Pin
	for i, r := range changed {
		id := "reload_" + rand.Text()
		calls = append(calls, protocol.FunctionCall{CallID: id, Name: loadToolName, Arguments: r.arguments})
		text := fmt.Sprintf("The skill %s has changed. What follows replaces its text earlier in this conversation: go by this from here on.\n", r.full()) + r.text
		outputs = append(outputs, protocol.FunctionCallOutput{CallID: id, OutputParts: []protocol.ContentPart{protocol.InputText{Text: text}}})
		pins = append(pins, hook.Pin{Item: i, Key: pinPrefix + r.full(), Version: r.version})
	}
	return hook.Added{Items: append(calls, outputs...), Pins: pins}
}

package media

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

type arguments interface {
	shape() string
	check() error
}

func decode[A arguments](name string, raw jsontext.Value) (A, error) {
	var args A
	if err := json.Unmarshal(raw, &args, json.RejectUnknownMembers(true)); err != nil {
		return args, fmt.Errorf("the arguments of %s are wrong: give %s: %w", name, args.shape(), err)
	}
	if err := args.check(); err != nil {
		return args, fmt.Errorf("the arguments of %s are wrong: %w", name, err)
	}
	return args, nil
}

func find[P protocol.ContentPart](branch []session.Entry, kind string, number int) (P, error) {
	count := 0
	for _, m := range session.Media(branch) {
		part, ok := m.Part.(P)
		if !ok {
			continue
		}
		if m.Number == number {
			return part, nil
		}
		count++
	}
	var none P
	switch count {
	case 0:
		return none, fmt.Errorf("there is no %s %d: the conversation has no %[1]ss", kind, number)
	case 1:
		return none, fmt.Errorf("there is no %s %d: the conversation has one, %[1]s 1", kind, number)
	}
	return none, fmt.Errorf("there is no %s %d: the conversation has %[1]ss 1 to %[3]d", kind, number, count)
}

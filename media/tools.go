package media

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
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

func find[P protocol.ContentPart](ctx context.Context, s *session.Session, kind string, number int) (P, error) {
	var none P
	count := 0
	for _, m := range session.Media(s.Branch()) {
		if _, ok := m.Part.(P); !ok {
			continue
		}
		if m.Number == number {
			part, err := s.Part(ctx, m.Entry, m.Index)
			if errors.Is(err, session.ErrMissingBytes) {
				return none, missing(m)
			}
			if err != nil {
				return none, fmt.Errorf("%s %d can't be read: %w", kind, number, err)
			}
			return part.(P), nil
		}
		count++
	}
	switch count {
	case 0:
		return none, fmt.Errorf("there is no %s %d: the conversation has no %[1]ss", kind, number)
	case 1:
		return none, fmt.Errorf("there is no %s %d: the conversation has one, %[1]s 1", kind, number)
	}
	return none, fmt.Errorf("there is no %s %d: the conversation has %[1]ss 1 to %[3]d", kind, number, count)
}

func missing(m session.Medium) error {
	kind := "image"
	if _, isClip := m.Part.(protocol.InputAudio); isClip {
		kind = "clip"
	}
	return fmt.Errorf("the file of %s %d is missing", kind, m.Number)
}

package skill

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const argumentsLine = "Where the skill's text says $ARGUMENTS, it means the person's message just before this."

var argumentsWord = regexp.MustCompile(`\$ARGUMENTS(\[?$|\[\D|[^\w\[])`)

func lineIf(has bool) string {
	if !has {
		return ""
	}
	return argumentsLine
}

func (a *answering) explainArguments(ctx context.Context, k known, l loading) (string, error) {
	if l.files != nil {
		line, err := a.library.text(ctx, l.opened, explainIn)
		if err == nil || !l.held || ctx.Err() != nil {
			return line, err
		}
		a.library.tell(ctx, k, fmt.Errorf("look for $ARGUMENTS in the loaded skill: %w", err))
	}
	return lineIf(argumentsWord.MatchString(a.loadedOutput(k))), nil
}

func explainIn(_ context.Context, files fs.FS) (string, error) {
	f, _, err := openBody(files)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	r := &failedRead{from: f.lines}
	has := argumentsWord.MatchReader(r)
	return lineIf(has), r.err
}

type failedRead struct {
	from io.RuneReader
	err  error
}

func (r *failedRead) ReadRune() (rune, int, error) {
	c, size, err := r.from.ReadRune()
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = fault(skillFile, err)
	}
	return c, size, err
}

func (a *answering) loadedOutput(k known) string {
	pin, _ := a.pin(k.full())
	id := ""
	for _, e := range a.session.Branch() {
		item, _ := e.Data.(session.Item)
		switch item := item.Item.(type) {
		case protocol.FunctionCall:
			if e.ID == pin.Entry {
				id = item.CallID
			}
		case protocol.FunctionCallOutput:
			if id != "" && item.CallID == id {
				var text strings.Builder
				for _, part := range item.OutputParts {
					if part, ok := part.(protocol.InputText); ok {
						text.WriteString(part.Text)
					}
				}
				return text.String()
			}
		}
	}
	return ""
}

package toolkit

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const pathSchema = `{"type":"string","description":"Absolute, in ~/, or relative to your space, the session's own directory."}`

type checked[A any] interface {
	*A
	check(home string) error
}

type arguments[A any] interface {
	checked[A]
	target() string
}

func define[A any, P arguments[A]](t *Toolkit, verb string, declared tool.Tool, run func(context.Context, *scope, A) (string, error)) tool.Tool {
	return defineResult[A, P](t, verb, declared, func(ctx context.Context, s *scope, args A) (tool.Result, error) {
		text, err := run(ctx, s, args)
		return tool.Text(text), err
	})
}

func defineResult[A any, P arguments[A]](t *Toolkit, verb string, declared tool.Tool, run func(context.Context, *scope, A) (tool.Result, error)) tool.Tool {
	declared.Key = cmp.Or(declared.Key, "path")
	return decoding[A, P](t, declared, func(ctx context.Context, call tool.Call, args A) (tool.Result, error) {
		s, err := t.places.scope(call)
		if err != nil {
			return tool.Result{}, err
		}
		result, err := run(ctx, s, args)
		if err == nil {
			return result, nil
		}
		err = fmt.Errorf("can't %s %s: %w", verb, P(&args).target(), err)
		if _, refused := errors.AsType[refusal](err); refused && s.writing {
			err = fmt.Errorf("%w; you may write only in %s", err, s.mayWrite())
		}
		if !utf8.ValidString(err.Error()) {
			err = errors.New(strings.ToValidUTF8(err.Error(), filetext.Replacement))
		}
		return tool.Result{}, err
	})
}

func decoding[A any, P checked[A]](t *Toolkit, declared tool.Tool, run func(context.Context, tool.Call, A) (tool.Result, error)) tool.Tool {
	declared.Normalize = func(_ context.Context, raw jsontext.Value) (jsontext.Value, error) {
		args, err := decode[A, P](t, declared.Name, raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(args)
	}
	declared.Run = func(ctx context.Context, call tool.Call) (tool.Result, error) {
		requireScratch(declared.Name, call)
		args, err := decode[A, P](t, declared.Name, call.Arguments)
		if err != nil {
			return tool.Result{}, err
		}
		return run(ctx, call, args)
	}
	return declared
}

func requireScratch(name string, call tool.Call) {
	if call.Scratch == nil {
		panic(fmt.Sprintf("toolkit: %s requires Call.Scratch", name))
	}
}

func decode[A any, P checked[A]](t *Toolkit, name string, raw jsontext.Value) (A, error) {
	var args A
	if err := json.Unmarshal(raw, &args, json.RejectUnknownMembers(true)); err != nil {
		return args, fmt.Errorf("the arguments of %s are wrong: %w", name, err)
	}
	if err := P(&args).check(t.places.home); err != nil {
		return args, fmt.Errorf("the arguments of %s are wrong: %w", name, err)
	}
	return args, nil
}

func (s *scope) mayWrite() string {
	return fmt.Sprintf("your space, %s, where a relative path starts%s", s.path, s.places.alsoWrite())
}

func (p *places) alsoWrite() string {
	var b strings.Builder
	for _, w := range p.write {
		b.WriteString(", and in " + w.real)
	}
	return b.String()
}

func (t *Toolkit) whereWritten() string {
	return "It works only in your space, where a relative path starts" + t.places.alsoWrite() + "."
}

type located struct {
	Path string `json:"path"`
}

func (l *located) target() string { return l.Path }

func (l *located) check(home string) error {
	if l.Path == "" {
		return errors.New("path is missing")
	}
	if strings.ContainsRune(l.Path, 0) {
		return errors.New("path has a zero byte")
	}
	path := filepath.Clean(expand(filepath.FromSlash(l.Path), home))
	if filepath.VolumeName(path) != "" && !filepath.IsAbs(path) {
		return fmt.Errorf("path %s names a drive but isn't absolute", l.Path)
	}
	if strings.HasPrefix(path, "~") {
		path = "." + string(filepath.Separator) + path
	}
	l.Path = path
	return nil
}

func (l *located) checkOptional(home string) error {
	if l.Path == "" {
		l.Path = "."
	}
	return l.check(home)
}

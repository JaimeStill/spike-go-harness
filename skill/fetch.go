package skill

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/JaimeStill/spike-go-harness/session"
)

var errChanged = errors.New("the skill changed since it was loaded, and the files it was loaded with are gone; load it again with " + loadToolName)

type opened struct {
	files   fs.FS
	names   []string
	version string
	digest  string
	dir     string
}

func within[T any](ctx context.Context, wait time.Duration, what string, do func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, wait, fmt.Errorf("it took longer than %v to %s", wait, what))
	defer cancel()
	type outcome struct {
		value T
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := do(ctx)
		done <- outcome{value, err}
	}()
	select {
	case o := <-done:
		if o.err != nil && ctx.Err() != nil {
			o.err = context.Cause(ctx)
		}
		return o.value, o.err
	case <-ctx.Done():
		var none T
		return none, context.Cause(ctx)
	}
}

func (l *Library) read(ctx context.Context, k known) (opened, error) {
	if k.dir != "" {
		return l.readThrough(ctx, ctx, k)
	}
	return l.readWithin(ctx, k)
}

func (l *Library) readWithin(ctx context.Context, k known) (opened, error) {
	return within(ctx, l.fetchWait, "read the skill from its source", func(reading context.Context) (opened, error) {
		return l.readThrough(ctx, reading, k)
	})
}

func (l *Library) readThrough(open, reading context.Context, k known) (opened, error) {
	files, err := l.source(k.source).Open(open, k.name)
	if err != nil {
		return opened{}, err
	}
	o := opened{files: files, version: k.version, dir: k.dir}
	if o.names, err = regularFiles(reading, bounded{reading, files}); err != nil {
		return opened{}, err
	}
	if o.version == "" {
		o.digest, err = digest(bounded{reading, files}, o.names)
		o.version = o.digest
	}
	return o, err
}

func (l *Library) open(ctx context.Context, k known) (opened, error) {
	if k.dir != "" {
		return l.read(ctx, k)
	}
	if digest, ok := l.digests.Load(k.versioned()); ok {
		if o, err := l.copyOf(ctx, k, k.version, digest.(string)); err == nil || ctx.Err() != nil {
			return o, err
		}
	}
	o, err := l.read(ctx, k)
	if err != nil {
		return opened{}, err
	}
	return l.settle(ctx, k, o)
}

func (l *Library) changed(ctx context.Context, k known, loaded string) (o opened, changed bool, err error) {
	if k.dir == "" && k.version != "" {
		o, err = l.open(ctx, k)
		return o, err == nil, err
	}
	if o, err = l.readWithin(ctx, k); err != nil || o.version == loaded {
		return opened{}, false, err
	}
	if k.dir == "" {
		o, err = l.settle(ctx, k, o)
	}
	return o, err == nil, err
}

func (l *Library) whereHeld(ctx context.Context, k known) (opened, error) {
	if k.dir != "" {
		return l.read(ctx, k)
	}
	o, err := l.openAt(ctx, k, k.version)
	if ctx.Err() != nil {
		return opened{}, context.Cause(ctx)
	}
	if err != nil {
		l.uncopied(ctx, k, err)
	}
	return o, nil
}

func (l *Library) text(ctx context.Context, o opened, do func(context.Context, fs.FS) (string, error)) (string, error) {
	if o.dir != "" {
		return do(ctx, o.files)
	}
	return within(ctx, l.fetchWait, "read a file of the skill from its source", func(ctx context.Context) (string, error) {
		return do(ctx, bounded{ctx, o.files})
	})
}

func (l *Library) openAt(ctx context.Context, k known, version string) (opened, error) {
	if k.dir != "" {
		files, err := l.source(k.source).Open(ctx, k.name)
		return opened{files: files, dir: k.dir}, err
	}
	if o, err := l.kept(ctx, k, version); err == nil || ctx.Err() != nil {
		return o, err
	}
	if k.version != "" && k.version != version {
		return opened{}, errChanged
	}
	o, err := l.read(ctx, k)
	if err != nil {
		return opened{}, err
	}
	if o.version != version {
		return opened{}, errChanged
	}
	return l.settle(ctx, k, o)
}

func (l *Library) settle(ctx context.Context, k known, o opened) (opened, error) {
	if o.digest != "" {
		if found, err := l.copyOf(ctx, k, o.version, o.digest); err == nil || ctx.Err() != nil {
			return found, err
		}
	}
	digest, err := l.copy(ctx, k, o)
	if err == nil {
		var found opened
		if found, err = l.copyOf(ctx, k, o.version, digest); err == nil {
			if k.version != "" {
				l.digests.Store(k.versioned(), digest)
			}
			return found, nil
		}
	}
	if ctx.Err() != nil {
		return opened{}, context.Cause(ctx)
	}
	l.uncopied(ctx, k, err)
	return o, nil
}

func (l *Library) uncopied(ctx context.Context, k known, err error) {
	l.tell(ctx, k, fmt.Errorf("copy the skill: %w", err))
}

func (l *Library) tell(ctx context.Context, k known, err error) {
	if l.report != nil {
		l.report(ctx, Report{Source: k.source, Skill: k.name, Err: err})
	}
}

func (l *Library) copy(ctx context.Context, k known, o opened) (string, error) {
	until := time.Now().Round(0).Add(l.fetchWait)
	return within(ctx, l.fetchWait, "copy the skill", func(ctx context.Context) (string, error) {
		s, err := l.cache.shelf(k, true)
		if err != nil {
			return "", err
		}
		defer func() { _ = s.Close() }()
		return s.copy(ctx, o.files, o.names, o.digest, until)
	})
}

func (l *Library) kept(ctx context.Context, k known, version string) (opened, error) {
	s, err := l.cache.shelf(k, false)
	if err != nil {
		return opened{}, err
	}
	digest := s.digestOf(version)
	_ = s.Close()
	if digest == "" {
		return opened{}, fs.ErrNotExist
	}
	return l.copyOf(ctx, k, version, digest)
}

func (l *Library) copyOf(ctx context.Context, k known, version, digest string) (opened, error) {
	s, err := l.cache.shelf(k, false)
	if err != nil {
		return opened{}, err
	}
	defer func() { _ = s.Close() }()
	if err := s.use(ctx, digest); err != nil {
		return opened{}, err
	}
	if version != digest {
		if err := s.record(version, digest); err != nil {
			return opened{}, err
		}
	}
	dir, err := s.OpenRoot(digest)
	if err != nil {
		return opened{}, err
	}
	context.AfterFunc(ctx, func() { _ = dir.Close() })
	files := bounded{ctx, dir.FS()}
	names, err := regularFiles(ctx, files)
	return opened{files: files, names: names, version: version, digest: digest, dir: dir.Name()}, err
}

func (k known) versioned() string { return k.full() + "\n" + k.version }

func (l *Library) named(full string) (known, bool) {
	source, name, _ := strings.Cut(full, ":")
	i := slices.IndexFunc(l.sources, func(s Named) bool { return s.Name == source })
	if i < 0 || checkSkillName(name) != nil {
		return known{}, false
	}
	return known{vendor: l.sources[i].Vendor, source: source, name: name}, true
}

func (l *Library) refresh(s *session.Session) {
	for key, pin := range session.Keyed(s.Branch()) {
		full, ok := strings.CutPrefix(key, pinPrefix)
		if !ok {
			continue
		}
		if k, ok := l.named(full); ok {
			l.cache.refresh(k, pin.Version)
		}
	}
}

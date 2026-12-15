package skill

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
)

type answering struct {
	library *Library
	session *session.Session
	policy  policy.Policy

	mu       sync.Mutex
	listings []listing
	catalog  catalog
	choices  map[string]string
}

func (a *answering) now() catalog {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.catalog
}

func (a *answering) fullName(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "", failure{ErrUnknown, "name is missing; give a skill's full name"}
	}
	if source, _, full := strings.Cut(name, ":"); full && slices.Contains(a.now().down, source) {
		return name, nil
	}
	k, err := a.resolve(ctx, name)
	if err != nil {
		return "", err
	}
	return k.full(), nil
}

func (a *answering) resolve(ctx context.Context, name string) (known, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.catalog.find(name)
	if _, missing := errors.AsType[unknown](err); missing && a.down(name) != nil {
		if err := a.listAgain(ctx, a.down(name)); err != nil {
			return known{}, err
		}
		i, err = a.catalog.find(name)
		if down := a.down(name); err != nil && down != nil {
			return known{}, failure{ErrUnavailable, fmt.Sprintf("%v; the skills of these sources are unavailable now: %s", err, strings.Join(down, ", "))}
		}
	}
	if err != nil {
		return known{}, err
	}
	return a.catalog.skills[i], nil
}

func (a *answering) down(name string) []string {
	source, _, full := strings.Cut(name, ":")
	if !full {
		return a.catalog.down
	}
	if slices.Contains(a.catalog.down, source) {
		return []string{source}
	}
	return nil
}

func (a *answering) listAgain(ctx context.Context, names []string) error {
	var sources []Named
	var at []int
	for i, s := range a.library.sources {
		if slices.Contains(names, s.Name) {
			sources, at = append(sources, s), append(at, i)
		}
	}
	listings := a.library.list(ctx, sources)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	for i, listed := range listings {
		a.listings[at[i]] = listed
	}
	a.catalog, _ = a.library.catalog(a.listings)
	return nil
}

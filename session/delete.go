package session

import (
	"context"
	"fmt"
	"slices"
)

// Delete deletes the session with id, its descendants, and the scratch of each. Its forks stay, and so
// does the session whose child it is. A session needn't be readable to be deleted.
//
// Every descendant goes before the session it is a child of, each one's scratch before its stream, and
// the named session last. So after an error what is left can still be found, and calling Delete again
// finishes it. Deleting a missing session succeeds, and deletes any descendants and scratch left of
// it.
//
// Delete before the sessions' use ends may leave something behind: Session.Scratch makes a deleted
// session's directory again, and Session.Child may store a child as its parent goes. Another Delete
// of the same id removes both.
//
// Delete fails, with the session still stored, when its scratch can't be removed, as when the default
// location is refused or the home directory can't be found, which Sessions.Program describes. It looks
// only in the location set now, so scratch made under another Program or ScratchDir stays.
func (s Sessions) Delete(ctx context.Context, id string) error {
	s.require("Delete")
	if err := s.delete(ctx, id); err != nil {
		return fmt.Errorf("session: deleting %q: %w", id, err)
	}
	return nil
}

func (s Sessions) delete(ctx context.Context, id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	for {
		descendants, err := s.descendants(ctx, id)
		if err != nil {
			return err
		}
		for _, descendant := range descendants {
			if err := s.deleteOne(ctx, descendant); err != nil {
				return err
			}
		}
		if len(descendants) == 0 {
			break
		}
	}
	if err := s.removeScratchUnder(id); err != nil {
		return err
	}
	return s.deleteOne(ctx, id)
}

func (s Sessions) descendants(ctx context.Context, id string) ([]string, error) {
	var ids []string
	for descendant, err := range s.under(ctx, id) {
		if err != nil {
			return nil, err
		}
		ids = append(ids, descendant)
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids, nil
}

func (s Sessions) deleteOne(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.removeScratch(id); err != nil {
		return err
	}
	return s.Streams.Delete(ctx, prefix+id)
}

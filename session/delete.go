package session

import (
	"context"
	"fmt"
	"slices"
)

// Delete deletes the session with id, its descendants, and the scratch and blobs of each. Its forks stay,
// and so does the session whose child it is. A session needn't be readable to be deleted, but only the
// blobs of the records that can be read are: the bytes that a record damaged or stored after a corrupt
// line refers to stay. A store that fails to read the stream for any other reason fails Delete.
//
// Every descendant goes before the session it is a child of, each one's scratch and then its blobs before
// its stream, and the named session last. So after an error what is left can still be found, and calling
// Delete again finishes it. Deleting a missing session succeeds, and deletes any descendants and scratch
// left of it.
//
// Delete before the sessions' use ends may leave something behind: Session.Scratch makes a deleted
// session's directory again, and Session.Child may store a child as its parent goes. Another Delete
// of the same id removes both, but not the blobs of an entry that was appended meanwhile.
//
// Delete fails, with the session still stored, when its scratch can't be removed, as when the default
// location is refused or the home directory can't be found, which Sessions.Program describes. It looks
// only in the location set now, so scratch made under another Program or ScratchDir stays. It fails the
// same way when a blob can't be deleted, or when an entry refers to one and Sessions has no place for blobs.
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
	if err := s.deleteBlobs(ctx, id); err != nil {
		return err
	}
	return s.Streams.Delete(ctx, prefix+id)
}

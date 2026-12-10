package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"iter"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/query"
)

const (
	pageSize      = 256
	aboveAlphabet = "{"
)

//go:embed statements/*.sql
var statementFiles embed.FS

var _ store.Streams = (*Streams)(nil)

// Streams is a store.Streams in the tables Migrations creates, over a sqlate session. An append
// claims its expected position on the stream's row in the transaction that stores its records, and
// a range over Read or List reads in pages, each a query whose connection is released before the
// loop body runs.
//
// A unique violation during an append, the trace of a concurrent append that committed first,
// matches store.ErrConflict as well as sqlate.ErrUniqueViolation. Every other error the session
// returns passes through matchable, so one matching sqlate.ErrConnectionFailed still does.
type Streams struct {
	db          *sqlate.DB
	position    query.Rows[store.Position]
	openStream  query.Statement
	claimStream query.Statement
	addRecord   query.Statement
	pageRecords query.Rows[store.Stored]
	pageNames   query.Rows[string]
	remove      query.Statement
}

// New returns the Streams over db, whose database the migration set Migrations returns has been
// applied to. New does no I/O, and Streams never closes db; the host owns its lifecycle. New panics
// when db is nil.
func New(db *sqlate.DB) *Streams {
	if db == nil {
		panic("postgres: New requires a DB")
	}
	statements := query.MustCatalog().MustCompile(statementFiles, "statements", db.Dialect())
	return &Streams{
		db:          db,
		position:    statements.Statement("stream_position").Scan(query.Scalar[store.Position]),
		openStream:  statements.Statement("open_stream"),
		claimStream: statements.Statement("claim_stream"),
		addRecord:   statements.Statement("add_record"),
		pageRecords: statements.Statement("page_records").Scan(scanStored),
		pageNames:   statements.Statement("page_names").Scan(query.Scalar[string]),
		remove:      statements.Statement("remove_stream"),
	}
}

// Append adds records to the end of stream, which must be at the position at.
func (s *Streams) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	if err := store.ValidateName(stream); err != nil {
		return 0, err
	}
	for _, r := range records {
		if err := r.Validate(); err != nil {
			return 0, err
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	end := at + store.Position(len(records))
	var err error
	if len(records) == 0 {
		err = s.check(ctx, stream, at)
	} else {
		_, err = s.db.Transact(ctx, func(tx *sqlate.Tx) (struct{}, error) {
			return struct{}{}, s.append(ctx, tx, stream, at, records)
		}, nil)
	}
	switch {
	case err == nil:
		return end, nil
	case errors.Is(err, store.ErrConflict):
		return 0, err
	case errors.Is(err, sqlate.ErrUniqueViolation):
		return 0, fmt.Errorf("%w: %q is not at %d: %w", store.ErrConflict, stream, at, err)
	default:
		return 0, fmt.Errorf("postgres: appending to %q: %w", stream, err)
	}
}

func (s *Streams) check(ctx context.Context, stream string, at store.Position) error {
	position, err := s.positionOf(ctx, stream)
	if err != nil {
		return err
	}
	if position != at {
		return fmt.Errorf("%w: %q is at %d, not %d", store.ErrConflict, stream, position, at)
	}
	return nil
}

func (s *Streams) append(ctx context.Context, tx *sqlate.Tx, stream string, at store.Position, records []store.Record) error {
	end := at + store.Position(len(records))
	claim := query.Args{"stream": stream, "at": int64(at), "position": int64(end)}
	if at == 0 {
		if _, err := s.openStream.Exec(ctx, tx, claim); err != nil {
			return err
		}
	} else {
		claimed, err := s.claimStream.Exec(ctx, tx, claim)
		if err != nil {
			return err
		}
		if claimed == 0 {
			return fmt.Errorf("%w: %q is not at %d", store.ErrConflict, stream, at)
		}
	}
	for i, r := range records {
		if _, err := s.addRecord.Exec(ctx, tx, query.Args{
			"stream":   stream,
			"position": int64(at) + int64(i) + 1,
			"kind":     r.Kind,
			"version":  int64(r.Version),
			"payload":  string(r.Payload),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Streams) positionOf(ctx context.Context, stream string) (store.Position, error) {
	positions, err := s.position.All(ctx, s.db, query.Args{"stream": stream})
	if err != nil || len(positions) == 0 {
		return 0, err
	}
	return positions[0], nil
}

// Read returns the records of stream after a position. A range fixes the stream's position when
// it starts and yields the records up to it.
func (s *Streams) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	return func(yield func(store.Stored, error) bool) {
		if err := store.ValidateName(stream); err != nil {
			yield(store.Stored{}, err)
			return
		}
		if err := ctx.Err(); err != nil {
			yield(store.Stored{}, err)
			return
		}
		end, err := s.positionOf(ctx, stream)
		if err != nil {
			yield(store.Stored{}, fmt.Errorf("postgres: reading %q: %w", stream, err))
			return
		}
		for cursor := max(after, 0); cursor < end; {
			if err := ctx.Err(); err != nil {
				yield(store.Stored{}, err)
				return
			}
			page, err := s.pageRecords.All(ctx, s.db, query.Args{"stream": stream, "after": int64(cursor), "until": int64(end), "size": pageSize})
			if err != nil {
				yield(store.Stored{}, fmt.Errorf("postgres: reading %q: %w", stream, err))
				return
			}
			if len(page) == 0 {
				return
			}
			for _, r := range page {
				if err := ctx.Err(); err != nil {
					yield(store.Stored{}, err)
					return
				}
				if !yield(r, nil) {
					return
				}
			}
			cursor = page[len(page)-1].Position
		}
	}
}

func scanStored(row query.Row) (store.Stored, error) {
	var stored store.Stored
	var version int64
	var payload []byte
	if err := row.Scan(&stored.Position, &stored.Kind, &version, &payload); err != nil {
		return store.Stored{}, err
	}
	stored.Version = int(version)
	stored.Payload = payload
	return stored, nil
}

// List returns the names of the streams that start with prefix, in byte order.
func (s *Streams) List(ctx context.Context, prefix string) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		if err := ctx.Err(); err != nil {
			yield("", err)
			return
		}
		if !startsName(prefix) {
			return
		}
		for cursor := ""; ; {
			if err := ctx.Err(); err != nil {
				yield("", err)
				return
			}
			page, err := s.pageNames.All(ctx, s.db, query.Args{"prefix": prefix, "bound": prefix + aboveAlphabet, "after": cursor, "size": pageSize})
			if err != nil {
				yield("", fmt.Errorf("postgres: listing %q: %w", prefix, err))
				return
			}
			for _, name := range page {
				if err := ctx.Err(); err != nil {
					yield("", err)
					return
				}
				if !yield(name, nil) {
					return
				}
			}
			if len(page) < pageSize {
				return
			}
			cursor = page[len(page)-1]
		}
	}
}

func startsName(prefix string) bool {
	shortest := prefix
	if last := len(prefix) - 1; last < 0 || !alphanumeric(prefix[last]) {
		shortest += "0"
	}
	return store.ValidateName(shortest) == nil
}

func alphanumeric(c byte) bool {
	return 'a' <= c && c <= 'z' || '0' <= c && c <= '9'
}

// Delete deletes stream and its records.
func (s *Streams) Delete(ctx context.Context, stream string) error {
	if err := store.ValidateName(stream); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.remove.Exec(ctx, s.db, query.Args{"stream": stream}); err != nil {
		return fmt.Errorf("postgres: deleting %q: %w", stream, err)
	}
	return nil
}

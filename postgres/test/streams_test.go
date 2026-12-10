package postgres_test

import (
	"context"
	"database/sql/driver"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/postgres"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/sqltest"
)

func open(t *testing.T, responses ...sqltest.Response) (*postgres.Streams, *sqltest.Recorder) {
	t.Helper()
	pool, rec := sqltest.Open(t, responses...)
	return postgres.New(sqlate.Wrap(pool, sqltest.Dialect{})), rec
}

func note(n int) store.Record {
	return store.Record{Kind: "note", Version: 1, Payload: fmt.Appendf(nil, `{"n":%d}`, n)}
}

func position(p int64) sqltest.Response {
	return sqltest.Response{Columns: []string{"position"}, Rows: [][]driver.Value{{p}}}
}

func none(columns ...string) sqltest.Response {
	return sqltest.Response{Columns: columns, Rows: [][]driver.Value{}}
}

func collect[V any](seq func(yield func(V, error) bool)) ([]V, error) {
	var values []V
	for v, err := range seq {
		if err != nil {
			return values, err
		}
		values = append(values, v)
	}
	return values, nil
}

func expectOps(t *testing.T, rec *sqltest.Recorder, want ...sqltest.Op) {
	t.Helper()
	if got := rec.Ops(); !slices.Equal(got, want) {
		t.Errorf("driver calls = %v, want %v", got, want)
	}
	if n := rec.Pending(); n != 0 {
		t.Errorf("%d scripted responses unused", n)
	}
	if n := rec.RowsLeaked(); n != 0 {
		t.Errorf("%d row sets left open", n)
	}
}

func TestNewRequiresDB(t *testing.T) {
	defer func() {
		if p, _ := recover().(string); !strings.HasPrefix(p, "postgres: ") || !strings.Contains(p, "DB") {
			t.Errorf("New(nil) panicked with %q, want a message from postgres naming the DB", p)
		}
	}()
	postgres.New(nil)
}

func TestNewSendsNothing(t *testing.T) {
	_, rec := open(t)
	expectOps(t, rec)
}

func TestMigrations(t *testing.T) {
	set, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if set.Name != postgres.Source || set.Table != "harness_schema_version" {
		t.Errorf("Migrations() is named %q in %q, want %q in harness_schema_version", set.Name, set.Table, postgres.Source)
	}
	if len(set.Migrations) == 0 {
		t.Fatal("Migrations() has no migrations")
	}
	for _, m := range set.Migrations {
		if m.Down == "" || !m.Transactional {
			t.Errorf("migration %d %s: want a down and a transaction", m.Version, m.Name)
		}
	}
}

func TestRefusedNameSendsNothing(t *testing.T) {
	streams, rec := open(t)
	for _, name := range []string{"", "Upper", "a//b", "../a", "a/", "a%"} {
		if _, err := streams.Append(t.Context(), name, 0, note(1)); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Append(%q) = %v, want ErrInvalidName", name, err)
		}
		if _, err := streams.Append(t.Context(), name, 0); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Append(%q) of no records = %v, want ErrInvalidName", name, err)
		}
		if _, err := collect(streams.Read(t.Context(), name, 0)); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Read(%q) = %v, want ErrInvalidName", name, err)
		}
		if err := streams.Delete(t.Context(), name); !errors.Is(err, store.ErrInvalidName) {
			t.Errorf("Delete(%q) = %v, want ErrInvalidName", name, err)
		}
	}
	expectOps(t, rec)
}

func TestRefusedRecordSendsNothing(t *testing.T) {
	streams, rec := open(t)
	for what, invalid := range map[string]store.Record{
		"a refused kind":     {Kind: "Note", Version: 1, Payload: jsontext.Value(`{}`)},
		"no version":         {Kind: "note", Payload: jsontext.Value(`{}`)},
		"no payload":         {Kind: "note", Version: 1},
		"two payload values": {Kind: "note", Version: 1, Payload: jsontext.Value("{}\n{}")},
	} {
		if _, err := streams.Append(t.Context(), "a", 0, note(1), invalid); !errors.Is(err, store.ErrInvalidRecord) {
			t.Errorf("Append of a record with %s = %v, want ErrInvalidRecord", what, err)
		}
	}
	expectOps(t, rec)
}

func TestRefusedPrefixListsNothing(t *testing.T) {
	streams, rec := open(t)
	for _, prefix := range []string{"s/1\x00", "s/1\xff", "S", "%", "s/*", "s/1 ", "é", "/", "-a", ".x", "a//", "s/-", strings.Repeat("a/", store.MaxName/2) + "a", "s/" + strings.Repeat("a", store.MaxSegment-1) + "-"} {
		names, err := collect(streams.List(t.Context(), prefix))
		if err != nil || len(names) != 0 {
			t.Errorf("List(%q) = %q, %v, want nothing", prefix, names, err)
		}
	}
	expectOps(t, rec)
}

func TestPartialNamePrefixLists(t *testing.T) {
	longest := strings.Repeat(strings.Repeat("a", 127)+"/", 4)[:store.MaxName-1] + "a"
	for _, prefix := range []string{"s/", "s/1", "a-", longest} {
		streams, rec := open(t, none("name"))
		if names, err := collect(streams.List(t.Context(), prefix)); err != nil || len(names) != 0 {
			t.Errorf("List(%q) = %q, %v, want nothing", prefix, names, err)
		}
		expectOps(t, rec, sqltest.OpQuery)
	}
}

func TestDoneContextSendsNothing(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithTimeout(t.Context(), 0)
	defer stop()
	for _, c := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"canceled", canceled, context.Canceled},
		{"expired", expired, context.DeadlineExceeded},
	} {
		t.Run(c.name, func(t *testing.T) {
			streams, rec := open(t)
			if _, err := streams.Append(c.ctx, "a", 0, note(1)); !errors.Is(err, c.want) {
				t.Errorf("Append = %v, want %v", err, c.want)
			}
			if _, err := streams.Append(c.ctx, "a", 0); !errors.Is(err, c.want) {
				t.Errorf("Append of no records = %v, want %v", err, c.want)
			}
			if _, err := collect(streams.Read(c.ctx, "a", 0)); !errors.Is(err, c.want) {
				t.Errorf("Read = %v, want %v", err, c.want)
			}
			if _, err := collect(streams.List(c.ctx, "a")); !errors.Is(err, c.want) {
				t.Errorf("List = %v, want %v", err, c.want)
			}
			if _, err := collect(streams.List(c.ctx, "S")); !errors.Is(err, c.want) {
				t.Errorf("List of a refused prefix = %v, want %v", err, c.want)
			}
			if err := streams.Delete(c.ctx, "a"); !errors.Is(err, c.want) {
				t.Errorf("Delete = %v, want %v", err, c.want)
			}
			expectOps(t, rec)
		})
	}
}

func TestAppendToNewStream(t *testing.T) {
	streams, rec := open(t, sqltest.Response{Affected: 1}, sqltest.Response{Affected: 1}, sqltest.Response{Affected: 1})
	got, err := streams.Append(t.Context(), "s/a", 0, note(1), note(2))
	if err != nil || got != 2 {
		t.Fatalf("Append = %d, %v, want 2", got, err)
	}
	expectOps(t, rec, sqltest.OpBegin, sqltest.OpExec, sqltest.OpExec, sqltest.OpExec, sqltest.OpCommit)
	execs := rec.SQL(sqltest.OpExec)
	if !strings.Contains(execs[0], "INSERT INTO harness_stream") {
		t.Errorf("the append at 0 began with %q, want the stream's row inserted", execs[0])
	}
	for _, c := range rec.Calls() {
		if c.Op == sqltest.OpExec && strings.Contains(c.SQL, "harness_record") && c.Args[4] != `{"n":1}` && c.Args[4] != `{"n":2}` {
			t.Errorf("a record was stored with the payload %v", c.Args[4])
		}
	}
}

func TestAppendClaimsPosition(t *testing.T) {
	streams, rec := open(t, sqltest.Response{Affected: 1}, sqltest.Response{Affected: 1})
	got, err := streams.Append(t.Context(), "s/a", 3, note(4))
	if err != nil || got != 4 {
		t.Fatalf("Append = %d, %v, want 4", got, err)
	}
	expectOps(t, rec, sqltest.OpBegin, sqltest.OpExec, sqltest.OpExec, sqltest.OpCommit)
	claim := rec.Calls()[1]
	if !strings.Contains(claim.SQL, "UPDATE harness_stream") || !slices.Contains(claim.Args, any(int64(3))) || !slices.Contains(claim.Args, any(int64(4))) {
		t.Errorf("the append at 3 claimed with %q %v, want the row moved from 3 to 4", claim.SQL, claim.Args)
	}
}

func TestAppendAtAnotherPosition(t *testing.T) {
	streams, rec := open(t, sqltest.Response{Affected: 0})
	if _, err := streams.Append(t.Context(), "s/a", 3, note(4), note(5)); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("Append to a stream not at 3 = %v, want ErrConflict", err)
	}
	expectOps(t, rec, sqltest.OpBegin, sqltest.OpExec, sqltest.OpRollback)
}

func TestUniqueViolationIsConflict(t *testing.T) {
	violation := func() sqltest.Response {
		return sqltest.Response{Err: &sqlate.ConstraintError{Class: sqlate.ErrUniqueViolation, Constraint: "harness_pk_stream", Err: errors.New("duplicate key")}}
	}
	for _, c := range []struct {
		name      string
		at        store.Position
		responses []sqltest.Response
		want      []sqltest.Op
	}{
		{"on the stream", 0, []sqltest.Response{violation()}, []sqltest.Op{sqltest.OpBegin, sqltest.OpExec, sqltest.OpRollback}},
		{"on a record", 2, []sqltest.Response{{Affected: 1}, {Affected: 1}, violation()}, []sqltest.Op{sqltest.OpBegin, sqltest.OpExec, sqltest.OpExec, sqltest.OpExec, sqltest.OpRollback}},
	} {
		t.Run(c.name, func(t *testing.T) {
			streams, rec := open(t, c.responses...)
			_, err := streams.Append(t.Context(), "s/a", c.at, note(1), note(2))
			if !errors.Is(err, store.ErrConflict) || !errors.Is(err, sqlate.ErrUniqueViolation) {
				t.Errorf("Append = %v, want ErrConflict and sqlate.ErrUniqueViolation", err)
			}
			if _, ok := errors.AsType[*sqlate.ConstraintError](err); !ok {
				t.Errorf("Append = %v, want sqlate's error kept as its cause", err)
			}
			expectOps(t, rec, c.want...)
		})
	}
}

func TestAppendNothingChecksPosition(t *testing.T) {
	for _, c := range []struct {
		name     string
		at       store.Position
		response sqltest.Response
		conflict bool
	}{
		{"to a missing stream at 0", 0, none("position"), false},
		{"to a missing stream at 1", 1, none("position"), true},
		{"to a stream at 2, at 2", 2, position(2), false},
		{"to a stream at 2, at 1", 1, position(2), true},
		{"to a stream at 2, at 0", 0, position(2), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			streams, rec := open(t, c.response)
			got, err := streams.Append(t.Context(), "s/a", c.at)
			switch {
			case c.conflict && !errors.Is(err, store.ErrConflict):
				t.Errorf("Append = %v, want ErrConflict", err)
			case !c.conflict && (err != nil || got != c.at):
				t.Errorf("Append = %d, %v, want %d", got, err, c.at)
			}
			expectOps(t, rec, sqltest.OpQuery)
		})
	}
}

func TestErrorsPassThrough(t *testing.T) {
	failure := errors.New("disk full")
	reset := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}
	for _, c := range []struct {
		name string
		err  error
		want error
	}{
		{"another error", failure, failure},
		{"a connection failure", reset, sqlate.ErrConnectionFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			streams, rec := open(t,
				sqltest.Response{Err: c.err},
				sqltest.Response{Affected: 1}, sqltest.Response{Err: c.err},
				sqltest.Response{Err: c.err},
				sqltest.Response{Err: c.err},
				sqltest.Response{Err: c.err},
			)
			_, err := streams.Append(t.Context(), "s/a", 0, note(1))
			checkPassed(t, "Append", err, c.want)
			_, err = streams.Append(t.Context(), "s/a", 0, note(1))
			checkPassed(t, "Append failing at its record", err, c.want)
			_, err = collect(streams.Read(t.Context(), "s/a", 0))
			checkPassed(t, "Read", err, c.want)
			_, err = collect(streams.List(t.Context(), "s/"))
			checkPassed(t, "List", err, c.want)
			checkPassed(t, "Delete", streams.Delete(t.Context(), "s/a"), c.want)
			expectOps(t, rec,
				sqltest.OpBegin, sqltest.OpExec, sqltest.OpRollback,
				sqltest.OpBegin, sqltest.OpExec, sqltest.OpExec, sqltest.OpRollback,
				sqltest.OpQuery,
				sqltest.OpQuery,
				sqltest.OpExec,
			)
		})
	}
}

func checkPassed(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) || errors.Is(err, store.ErrConflict) {
		t.Errorf("%s = %v, want an error matching %v and not ErrConflict", what, err, want)
	}
}

func TestBeginFailureIsConnectionFailure(t *testing.T) {
	streams, rec := open(t)
	rec.FailBegin = errors.New("too many connections")
	if _, err := streams.Append(t.Context(), "s/a", 0, note(1)); !errors.Is(err, sqlate.ErrConnectionFailed) {
		t.Errorf("Append = %v, want ErrConnectionFailed", err)
	}
}

func TestReadReleasesItsRowsBeforeTheBody(t *testing.T) {
	records := sqltest.Response{
		Columns: []string{"position", "kind", "version", "payload"},
		Rows: [][]driver.Value{
			{int64(2), "note", int64(1), []byte(`{"n":2}`)},
			{int64(3), "note", int64(2), []byte(`{"n":3}`)},
		},
	}
	streams, rec := open(t, position(3), records)
	var got []store.Stored
	for stored, err := range streams.Read(t.Context(), "s/a", 1) {
		if err != nil {
			t.Fatal(err)
		}
		if n := rec.RowsLeaked(); n != 0 {
			t.Errorf("the loop body ran with %d row sets open", n)
		}
		got = append(got, stored)
	}
	if len(got) != 2 || got[0].Position != 2 || got[1].Position != 3 || got[1].Version != 2 || string(got[1].Payload) != `{"n":3}` {
		t.Errorf("Read yielded %+v", got)
	}
	expectOps(t, rec, sqltest.OpQuery, sqltest.OpQuery)
}

func TestReadOfMissingStream(t *testing.T) {
	streams, rec := open(t, none("position"))
	if got, err := collect(streams.Read(t.Context(), "s/a", 0)); err != nil || len(got) != 0 {
		t.Errorf("Read of a missing stream = %v, %v, want nothing", got, err)
	}
	expectOps(t, rec, sqltest.OpQuery)
}

func TestReadAfterTheEndSendsOneQuery(t *testing.T) {
	streams, rec := open(t, position(3))
	if got, err := collect(streams.Read(t.Context(), "s/a", 3)); err != nil || len(got) != 0 {
		t.Errorf("Read after the stream's position = %v, %v, want nothing", got, err)
	}
	expectOps(t, rec, sqltest.OpQuery)
}

func TestListReleasesItsRowsBeforeTheBody(t *testing.T) {
	names := sqltest.Response{Columns: []string{"name"}, Rows: [][]driver.Value{{"s/1"}, {"s/1_x"}}}
	streams, rec := open(t, names)
	var got []string
	for name, err := range streams.List(t.Context(), "s/1") {
		if err != nil {
			t.Fatal(err)
		}
		if n := rec.RowsLeaked(); n != 0 {
			t.Errorf("the loop body ran with %d row sets open", n)
		}
		got = append(got, name)
	}
	if !slices.Equal(got, []string{"s/1", "s/1_x"}) {
		t.Errorf("List yielded %q", got)
	}
	expectOps(t, rec, sqltest.OpQuery)
	if args := rec.Calls()[len(rec.Calls())-1].Args; !slices.Contains(args, any("s/1")) || slices.ContainsFunc(args, func(a any) bool { s, _ := a.(string); return strings.ContainsAny(s, "%*") }) {
		t.Errorf("List bound %v, want the prefix as given, with no pattern", args)
	}
}

func TestDeleteMissingStream(t *testing.T) {
	streams, rec := open(t, sqltest.Response{Affected: 0})
	if err := streams.Delete(t.Context(), "s/a"); err != nil {
		t.Errorf("Delete of a missing stream = %v", err)
	}
	expectOps(t, rec, sqltest.OpExec)
}

package postgres_test

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/postgres"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/storetest"
	"github.com/standards-lab/go-database"
	provider "github.com/standards-lab/go-database/postgres"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/migrate"
	dialect "github.com/standards-lab/sqlate/postgres"
	"github.com/standards-lab/sqlate/postgres/pgtest"
)

const dsnEnv = "POSTGRES_DSN"

const timeout = 30 * time.Second

func requireServer(t *testing.T) {
	t.Helper()
	if os.Getenv(dsnEnv) == "" {
		t.Skipf("%s not set; mise run acceptance sets it", dsnEnv)
	}
}

func migrations(t *testing.T) migrate.Set {
	t.Helper()
	set, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func bounded(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)
	return ctx
}

func TestStreamsOverPostgreSQL(t *testing.T) {
	requireServer(t)
	db := pgtest.Migrated(t, dsnEnv, postgres.Source, migrations(t)).Session()
	storetest.RunStreams(t, func(*testing.T) store.Streams {
		return postgres.New(db)
	})
}

func TestMigrationsUpAndDown(t *testing.T) {
	requireServer(t)
	d := pgtest.Create(t, dsnEnv, postgres.Source)
	set := migrations(t)
	m, err := migrate.New(d.Session(), []migrate.Set{set}, migrate.Options{})
	if err != nil {
		t.Fatalf("migrate.New: %v", err)
	}
	latest := set.Migrations[len(set.Migrations)-1].Version
	tables := func(want bool) {
		t.Helper()
		for _, table := range []string{"harness_stream", "harness_record"} {
			var exists bool
			if err := d.Pool.QueryRowContext(bounded(t), "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
				t.Fatalf("look up %s: %v", table, err)
			}
			if exists != want {
				t.Errorf("table %s exists = %v, want %v", table, exists, want)
			}
		}
	}
	at := func(want int) {
		t.Helper()
		v, err := m.Version(bounded(t))
		if err != nil {
			t.Fatalf("Version: %v", err)
		}
		if v.Version != want || v.Dirty {
			t.Errorf("Version = %+v, want %d and clean", v, want)
		}
	}
	up := func() {
		t.Helper()
		if err := m.Up(bounded(t)); err != nil {
			t.Fatalf("Up: %v", err)
		}
		if err := m.Verify(bounded(t)); err != nil {
			t.Fatalf("Verify: %v", err)
		}
		at(latest)
		tables(true)
	}
	up()
	if err := m.Down(bounded(t), len(set.Migrations)); err != nil {
		t.Fatalf("Down: %v", err)
	}
	at(0)
	tables(false)
	up()
}

func TestStreamsOverGoDatabase(t *testing.T) {
	requireServer(t)
	d := pgtest.Create(t, dsnEnv, postgres.Source)
	u, err := url.Parse(d.DSN)
	if err != nil {
		t.Fatalf("parse %s: %v", dsnEnv, err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("the port of %s: %v", dsnEnv, err)
	}
	password, _ := u.User.Password()
	cfg := database.Config{
		Host:     u.Hostname(),
		Port:     &port,
		Name:     u.Path[1:],
		User:     u.User.Username(),
		Password: password,
		Options:  map[string]string{"sslmode": u.Query().Get("sslmode")},
	}
	if err := cfg.Finalize(""); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	pool, err := provider.New(cfg)
	if err != nil {
		t.Fatalf("postgres provider New: %v", err)
	}
	if err := pool.Start(bounded(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := pool.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	})
	db := sqlate.Wrap(pool.Conn(), dialect.Dialect{})
	m, err := migrate.New(db, []migrate.Set{migrations(t)}, migrate.Options{})
	if err != nil {
		t.Fatalf("migrate.New: %v", err)
	}
	if err := m.Up(bounded(t)); err != nil {
		t.Fatalf("Up: %v", err)
	}
	storetest.RunStreams(t, func(*testing.T) store.Streams {
		return postgres.New(db)
	})
}

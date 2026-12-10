package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/JaimeStill/spike-go-harness/postgres"
	"github.com/JaimeStill/spike-go-harness/storetest"
	"github.com/standards-lab/sqlate/postgres/pgtest"
)

const poolSize = 25

func BenchmarkStreams(b *testing.B) {
	if os.Getenv(dsnEnv) == "" {
		b.Skipf("%s not set; mise run measure sets it", dsnEnv)
	}
	set, err := postgres.Migrations()
	if err != nil {
		b.Fatal(err)
	}
	storetest.BenchStreams(b, func(b *testing.B) storetest.Backend {
		d := pgtest.Migrated(b, dsnEnv, postgres.Source, set)
		d.Pool.SetMaxOpenConns(poolSize)
		d.Pool.SetMaxIdleConns(poolSize)
		return storetest.Backend{
			Streams: postgres.New(d.Session()),
			Size: func(ctx context.Context) (int64, error) {
				var size int64
				err := d.Pool.QueryRowContext(ctx,
					"SELECT pg_total_relation_size('harness_stream') + pg_total_relation_size('harness_record')",
				).Scan(&size)
				return size, err
			},
			Report: func(b *testing.B) {
				b.ReportMetric(float64(d.Pool.Stats().MaxOpenConnections), "pool-conns")
			},
		}
	})
}

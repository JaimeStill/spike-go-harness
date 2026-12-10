module github.com/JaimeStill/spike-go-harness/postgres

go 1.27

require (
	github.com/standards-lab/go-database v0.14.0
	github.com/standards-lab/go-database/postgres v0.8.0
	github.com/standards-lab/sqlate v0.9.0
	github.com/standards-lab/sqlate/postgres v0.10.0
)

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/aclements/go-moremath v0.0.0-20210112150236-f10218a38794 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.13.0 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/standards-lab/go-core v0.15.0 // indirect
	github.com/standards-lab/sqlate/sqlint v0.5.0 // indirect
	golang.org/x/perf v0.0.0-20261209194708-331cfee220ce // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

tool (
	github.com/standards-lab/sqlate/sqlint/cmd/sqlint
	golang.org/x/perf/cmd/benchstat
)

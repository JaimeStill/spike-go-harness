package postgres

import (
	"embed"
	"fmt"

	"github.com/standards-lab/sqlate/migrate"
)

// Source is the migration set's name and the prefix of every object the set creates.
const Source = "harness"

const historyTable = Source + "_schema_version"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the migration set that creates the tables of streams and their records, named
// Source and recorded in the history table harness_schema_version, apart from the host's own. A host
// declares it beneath its own set in migrate.New.
func Migrations() (migrate.Set, error) {
	files, err := migrate.Files(migrationFiles, "migrations")
	if err != nil {
		return migrate.Set{}, fmt.Errorf("postgres: %w", err)
	}
	return migrate.Set{Name: Source, Table: historyTable, Migrations: files}, nil
}

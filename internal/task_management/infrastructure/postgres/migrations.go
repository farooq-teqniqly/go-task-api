package postgres

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Schema is the Postgres schema that holds this context's tables.
const Schema = "task_management"

// Migrations returns this context's migration files, rooted for shared_kernel/migrate to apply
// to Schema.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err) // the embedded directory always exists, so a failure is a build bug
	}
	return sub
}

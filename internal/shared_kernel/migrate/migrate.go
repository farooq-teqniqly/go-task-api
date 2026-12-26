// Package migrate applies embedded, versioned SQL files to one Postgres schema. It knows nothing
// about any context's tables: a context passes its own schema name and its own files.
package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"time"
)

var (
	schemaName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	fileName   = regexp.MustCompile(`^(\d+)_[A-Za-z0-9_]+\.sql$`)
)

// unlockTimeout bounds releasing the lock, which runs after the caller's context may be done.
const unlockTimeout = 10 * time.Second

type migration struct {
	version  int64
	file     string
	sql      string
	checksum string
}

// Apply creates schema if needed and applies, in version order, every migration in migrations
// that the schema's schema_migrations table does not record yet. Each file is named
// NNNN_description.sql with a version above zero and sits at the root of migrations; its SQL runs
// in one transaction with search_path set to schema, so it may use unqualified table names.
//
// A Postgres advisory lock per schema serializes concurrent runners, so each version is applied
// once however many instances start together. A failing version rolls back and is reported with
// its number; versions applied before it stay applied.
func Apply(ctx context.Context, db *sql.DB, schema string, migrations fs.FS) error {
	if !schemaName.MatchString(schema) {
		return fmt.Errorf("invalid schema name %q: want 1 to 63 lowercase letters, digits and underscores, starting with a letter", schema)
	}

	pending, err := load(migrations)
	if err != nil {
		return err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquiring connection: %w", err)
	}
	defer conn.Close() //nolint:errcheck // closing a pooled connection after the work is done has no useful recovery

	return withLock(ctx, conn, schema, func() error { return run(ctx, conn, schema, pending) })
}

func load(migrations fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(migrations, ".")
	if err != nil {
		return nil, fmt.Errorf("reading migrations: %w", err)
	}

	var all []migration
	seen := map[int64]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration file %q: name must be NNNN_description.sql", e.Name())
		}
		version, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || version < 1 {
			return nil, fmt.Errorf("migration file %q: version must be a number above zero", e.Name())
		}
		if other, dup := seen[version]; dup {
			return nil, fmt.Errorf("migration files %q and %q share version %d", other, e.Name(), version)
		}
		seen[version] = e.Name()

		body, err := fs.ReadFile(migrations, e.Name())
		if err != nil {
			return nil, fmt.Errorf("reading migration file %q: %w", e.Name(), err)
		}
		sum := sha256.Sum256(body)
		all = append(all, migration{version: version, file: e.Name(), sql: string(body), checksum: hex.EncodeToString(sum[:])})
	}
	if len(all) == 0 {
		return nil, errors.New("no migration files found")
	}

	sort.Slice(all, func(i, j int) bool { return all[i].version < all[j].version })

	return all, nil
}

func withLock(ctx context.Context, conn *sql.Conn, schema string, fn func() error) (err error) {
	const key = "hashtextextended($1, 0)"
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock("+key+")", "migrate:"+schema); err != nil {
		return fmt.Errorf("taking migration lock for schema %s: %w", schema, err)
	}
	defer func() {
		// The caller's context may be done by now; the lock must still be released, but not forever.
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
		defer cancel()
		_, unlockErr := conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock("+key+")", "migrate:"+schema)
		if unlockErr != nil {
			// A connection that still holds the lock must not return to the pool, or every later runner for this schema would wait on it forever.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn }) // the error only reports that the connection was discarded
			err = errors.Join(err, fmt.Errorf("releasing migration lock for schema %s: %w", schema, unlockErr))
		}
	}()

	return fn()
}

func run(ctx context.Context, conn *sql.Conn, schema string, all []migration) error {
	quoted := `"` + schema + `"` // schemaName has already restricted schema to characters that need no escaping

	setup := "CREATE SCHEMA IF NOT EXISTS " + quoted + ";" +
		"CREATE TABLE IF NOT EXISTS " + quoted + ".schema_migrations (" +
		"version bigint PRIMARY KEY, name text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())"
	if _, err := conn.ExecContext(ctx, setup); err != nil { // NOSONAR: quoted is validated by schemaName; DDL cannot be parameterized
		return fmt.Errorf("preparing schema %s: %w", schema, err)
	}

	applied, err := appliedVersions(ctx, conn, quoted)
	if err != nil {
		return err
	}

	for _, m := range all {
		if rec, done := applied[m.version]; done {
			if rec.name != m.file || rec.checksum != m.checksum {
				return fmt.Errorf("version %d (%s) was applied as %s with different content; applied migrations must not change",
					m.version, m.file, rec.name)
			}
			continue
		}
		if err := applyOne(ctx, conn, quoted, m); err != nil {
			return fmt.Errorf("applying version %d (%s): %w", m.version, m.file, err)
		}
	}

	return nil
}

type record struct{ name, checksum string }

func appliedVersions(ctx context.Context, conn *sql.Conn, quoted string) (map[int64]record, error) {
	rows, err := conn.QueryContext(ctx, "SELECT version, name, checksum FROM "+quoted+".schema_migrations") // NOSONAR: validated identifier
	if err != nil {
		return nil, fmt.Errorf("reading applied versions: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports any failure that matters

	applied := map[int64]record{}
	for rows.Next() {
		var v int64
		var rec record
		if err := rows.Scan(&v, &rec.name, &rec.checksum); err != nil {
			return nil, fmt.Errorf("reading applied versions: %w", err)
		}
		applied[v] = rec
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading applied versions: %w", err)
	}

	return applied, nil
}

func applyOne(ctx context.Context, conn *sql.Conn, quoted string, m migration) (err error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting transaction: %w", err)
	}
	defer func() {
		if err != nil {
			// A failed rollback leaves the connection to be discarded by the pool; the original error is the one to report.
			_ = tx.Rollback()
		}
	}()

	if _, err = tx.ExecContext(ctx, "SET LOCAL search_path TO "+quoted); err != nil { // NOSONAR: validated identifier
		return err
	}
	if _, err = tx.ExecContext(ctx, m.sql); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO "+quoted+".schema_migrations (version, name, checksum) VALUES ($1, $2, $3)", m.version, m.file, m.checksum) // NOSONAR: validated identifier
	if err != nil {
		return err
	}

	return tx.Commit()
}

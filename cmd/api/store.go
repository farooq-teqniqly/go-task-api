package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	neturl "net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/in_memory"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
)

const (
	// databaseConnectWindow is how long startup keeps retrying the first connection, so the API
	// can start alongside a database that is still coming up (compose, a kind pod).
	databaseConnectWindow = 30 * time.Second
	// migrationTimeout bounds the migrations, which wait on a per-schema advisory lock that another
	// instance may hold, so a stuck lock or stalled database ends startup with an error.
	migrationTimeout = 2 * time.Minute
	initialBackoff   = 250 * time.Millisecond
	maxBackoff       = 5 * time.Second
)

// openTaskRepository returns the task repository to serve from and a function that releases it.
// With DATABASE_URL unset it is the in-memory repository. With it set, it opens a Postgres
// pool, retries the first connection for up to window, and applies the context's migrations; any
// failure is an error, and there is no fallback to in-memory, so a misconfigured deployment
// stops instead of silently losing data on restart.
func openTaskRepository(ctx context.Context, getenv func(string) string, window time.Duration) (domain.TaskRepository, func(), error) {
	url := getenv("DATABASE_URL")
	if url == "" {
		return in_memory.NewTaskRepository(), releaseNothing, nil
	}

	pool, err := connectPool(ctx, url, window)
	if err != nil {
		return nil, nil, err
	}
	if err := migratePool(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	}

	return postgres.NewTaskRepository(pool), pool.Close, nil
}

// releaseNothing is the release function of a repository that holds no resources.
func releaseNothing() {
	// The in-memory repository owns nothing that needs closing.
}

func connectPool(ctx context.Context, url string, window time.Duration) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, invalidURLError(url)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("opening database pool: %w", err)
	}

	err = retryWithBackoff(ctx, window, initialBackoff, pool.Ping)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	slog.Info("connected to the database")

	return pool, nil
}

// invalidURLError explains why url failed to parse without quoting any of it: parse errors echo
// their input, and the URL carries the password.
func invalidURLError(url string) error {
	const prefix = "reading DATABASE_URL: "
	u, err := neturl.Parse(url)
	switch {
	case err != nil:
		return errors.New(prefix + "not a valid URL")
	case u.Scheme != "postgres" && u.Scheme != "postgresql":
		return errors.New(prefix + `the scheme must be "postgres" or "postgresql"`)
	default:
		return errors.New(prefix + "a host, port or query parameter is not valid")
	}
}

func migratePool(ctx context.Context, pool *pgxpool.Pool) error {
	db := stdlib.OpenDBFromPool(pool)
	defer closeSQL(db)

	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	slog.Info("applying database migrations")

	if err := migrate.Apply(ctx, db, postgres.Schema, postgres.Migrations()); err != nil {
		return fmt.Errorf("running database migrations: %w", err)
	}
	slog.Info("database migrations applied")

	return nil
}

// closeSQL closes the database/sql view of the pool. The pool itself stays open for the caller.
func closeSQL(db *sql.DB) {
	if err := db.Close(); err != nil {
		slog.Warn("closing the migration connection", "error", err)
	}
}

// retryWithBackoff calls attempt until it succeeds or window has
// passed, waiting initial, then twice as long each time up to maxBackoff, between calls. Each
// attempt gets a context that ends with the window, so a hung connection cannot outlast it. The
// error is the last one attempt returned.
func retryWithBackoff(ctx context.Context, window, initial time.Duration, attempt func(context.Context) error) error {
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, window)
	defer cancel()

	delay := initial
	for n := 1; ; n++ {
		err := attempt(ctx)
		if err == nil {
			return nil
		}
		slog.Warn("database not ready, retrying", "attempt", n, "retry_in", delay.String(), "error", err)

		select {
		case <-ctx.Done():
			if parentErr := parent.Err(); parentErr != nil {
				return fmt.Errorf("stopped after %d attempts: %w", n, parentErr)
			}
			return fmt.Errorf("gave up after %d attempts over %s: %w", n, window, err)
		case <-time.After(delay):
		}
		delay = min(delay*2, maxBackoff)
	}
}

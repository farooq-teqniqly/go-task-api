package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

var pg *testsupport.Postgres

func TestMain(m *testing.M) {
	os.Exit(testsupport.RunMain(m, func(p *testsupport.Postgres) { pg = p }))
}

func envWith(databaseURL string) func(string) string {
	return func(key string) string {
		if key == "DATABASE_URL" {
			return databaseURL
		}

		return ""
	}
}

func TestOpenStore_DatabaseURLUnset_ReturnsError(t *testing.T) {
	t.Parallel()

	db, _, err := openStore(context.Background(), envWith(""), time.Second, slog.Default())

	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Errorf("openStore() error = %v, want one saying DATABASE_URL is required", err)
	}
	if db != nil {
		t.Errorf("store = %T, want nil", db)
	}
}

func TestOpenStore_DatabaseURLSet_ServesTasksFromPostgresAcrossRestart(t *testing.T) {
	t.Parallel()
	dsn := pg.NewDatabase(t)

	issuer := testsupport.NewIssuer(t)
	token := tokenFor(t, issuer, "ada", "subscriber")
	first := handlerOverPostgres(t, dsn, issuer, slog.Default())
	created := httptest.NewServer(first)
	resp, body := postTask(t, created.URL, token, "Survive a restart")
	created.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /tasks status = %d, want %d; body = %s", resp.StatusCode, http.StatusCreated, body)
	}

	restarted := httptest.NewServer(handlerOverPostgres(t, dsn, issuer, slog.Default()))
	t.Cleanup(restarted.Close)
	list := getTasks(t, restarted.URL, token)

	if !strings.Contains(list, "Survive a restart") {
		t.Errorf("GET /tasks after restart = %s, want it to contain the task created before", list)
	}
}

func handlerOverPostgres(t *testing.T, dsn string, issuer *testsupport.Issuer, logger *slog.Logger) http.Handler {
	t.Helper()
	db, closeStore, err := openStore(context.Background(), envWith(dsn), 5*time.Second, slog.Default())
	if err != nil {
		t.Fatalf("openStore() error = %v", err)
	}
	t.Cleanup(closeStore)
	cfg := userhttp.Config{Issuer: issuer.URL, Audience: "go-task-api", KeysURL: issuer.KeysURL}
	h, err := newHandler(testNow, db, cfg, logger)
	if err != nil {
		t.Fatalf("newHandler() error = %v", err)
	}

	return h
}

func getTasks(t *testing.T, baseURL, token string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+"/tasks", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading body: %v", err)
	}

	return string(body)
}

func TestOpenStore_DatabaseUnreachable_ReturnsErrorWithinWindow(t *testing.T) {
	t.Parallel()
	started := time.Now()

	db, _, err := openStore(context.Background(),
		envWith("postgres://postgres:x@127.0.0.1:1/postgres?sslmode=disable"), 600*time.Millisecond, slog.Default())

	if err == nil || db != nil {
		t.Fatalf("openStore() = %v, %v; want nil store and an error", db, err)
	}
	if !strings.Contains(err.Error(), "database") {
		t.Errorf("error = %q, want it to say the database could not be reached", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Errorf("gave up after %s, want about the 600ms window", elapsed)
	}
}

func TestOpenStore_InvalidDatabaseURL_ReturnsHintWithoutRetryingOrLeakingURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{"not a URL", "://user:hunter2@host/db", "not a valid URL"},
		{"wrong scheme", "mysql://user:hunter2@host/db", "scheme"},
		{"bad parameter", "postgres://user:hunter2@host/db?sslmode=bogus", "host, port or query"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			started := time.Now()

			_, _, err := openStore(context.Background(), envWith(tt.url), time.Minute, slog.Default())

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("openStore() error = %v, want it to contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error = %q, want it not to quote the password", err)
			}
			if elapsed := time.Since(started); elapsed > 5*time.Second {
				t.Errorf("took %s, want an immediate failure for a malformed URL", elapsed)
			}
		})
	}
}

func TestOpenStore_MigrationFails_ReturnsErrorAndNoRepository(t *testing.T) {
	t.Parallel()
	dsn := pg.NewDatabase(t)
	tamperWithAppliedMigration(t, dsn)

	db, _, err := openStore(context.Background(), envWith(dsn), 5*time.Second, slog.Default())

	if err == nil || db != nil {
		t.Fatalf("openStore() = %v, %v; want nil store and an error", db, err)
	}
	if !strings.Contains(err.Error(), "migrat") {
		t.Errorf("error = %q, want it to mention the migration", err)
	}
}

func tamperWithAppliedMigration(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := migrate.Apply(ctx, db, postgres.Schema, postgres.Migrations()); err != nil {
		t.Fatalf("migrate.Apply() error = %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE "+postgres.Schema+".schema_migrations SET checksum = 'tampered'"); err != nil {
		t.Fatalf("tampering with schema_migrations: %v", err)
	}
}

func TestRetryWithBackoff_FailsThenSucceeds_ReturnsNilAfterRetrying(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32

	err := retryWithBackoff(context.Background(), 5*time.Second, time.Millisecond, func(context.Context) error {
		if calls.Add(1) < 3 {
			return errors.New("not yet")
		}

		return nil
	})

	if err != nil || calls.Load() != 3 {
		t.Errorf("retryWithBackoff() = %v after %d calls, want nil after 3", err, calls.Load())
	}
}

func TestRetryWithBackoff_AlwaysFails_ReturnsLastErrorAfterWindow(t *testing.T) {
	t.Parallel()
	last := errors.New("connection refused")

	err := retryWithBackoff(context.Background(), 100*time.Millisecond, time.Millisecond,
		func(context.Context) error { return last })

	if !errors.Is(err, last) {
		t.Errorf("retryWithBackoff() error = %v, want it to wrap %v", err, last)
	}
}

func TestRetryWithBackoff_ParentCancelled_ReportsCancellationNotTimeout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := retryWithBackoff(ctx, time.Minute, time.Millisecond,
		func(context.Context) error { return errors.New("connection refused") })

	if !errors.Is(err, context.Canceled) {
		t.Errorf("retryWithBackoff() error = %v, want it to wrap %v", err, context.Canceled)
	}
}

// Not parallel: it sets environment variables, and serve replaces the default logger.
func TestServe_InvalidDatabaseURL_ReturnsErrorBeforeListening(t *testing.T) {
	logger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(logger) })
	t.Setenv("DATABASE_URL", "mysql://user:secret@host/db")
	// An unusable port, so a serve that listened first would fail with a different error.
	t.Setenv("PORT", "not-a-port")

	err := serve()

	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("serve() error = %v, want one about DATABASE_URL", err)
	}
}

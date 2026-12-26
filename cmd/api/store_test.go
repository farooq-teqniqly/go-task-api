package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/in_memory"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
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

func TestOpenTaskRepository_DatabaseURLUnset_ReturnsInMemoryRepository(t *testing.T) {
	t.Parallel()

	repo, closeRepo, err := openTaskRepository(context.Background(), envWith(""), time.Second)
	if err != nil {
		t.Fatalf("openTaskRepository() error = %v", err)
	}
	t.Cleanup(closeRepo)

	if _, ok := repo.(*in_memory.TaskRepository); !ok {
		t.Errorf("repository = %T, want *in_memory.TaskRepository", repo)
	}
}

func TestOpenTaskRepository_DatabaseURLSet_ServesTasksFromPostgresAcrossRestart(t *testing.T) {
	t.Parallel()
	dsn := pg.NewDatabase(t)

	first := handlerOverPostgres(t, dsn)
	created := httptest.NewServer(first)
	resp, body := postTask(t, created.URL, "Survive a restart")
	created.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /tasks status = %d, want %d; body = %s", resp.StatusCode, http.StatusCreated, body)
	}

	restarted := httptest.NewServer(handlerOverPostgres(t, dsn))
	t.Cleanup(restarted.Close)
	list := getTasks(t, restarted.URL)

	if !strings.Contains(list, "Survive a restart") {
		t.Errorf("GET /tasks after restart = %s, want it to contain the task created before", list)
	}
}

func handlerOverPostgres(t *testing.T, dsn string) http.Handler {
	t.Helper()
	repo, closeRepo, err := openTaskRepository(context.Background(), envWith(dsn), 5*time.Second)
	if err != nil {
		t.Fatalf("openTaskRepository() error = %v", err)
	}
	t.Cleanup(closeRepo)
	h, err := newHandler(testNow, repo)
	if err != nil {
		t.Fatalf("newHandler() error = %v", err)
	}

	return h
}

func getTasks(t *testing.T, baseURL string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+"/tasks", nil)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	req.Header.Set("X-Owner-ID", testOwner)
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

func TestOpenTaskRepository_DatabaseUnreachable_ReturnsErrorWithinWindow(t *testing.T) {
	t.Parallel()
	started := time.Now()

	repo, _, err := openTaskRepository(context.Background(),
		envWith("postgres://postgres:x@127.0.0.1:1/postgres?sslmode=disable"), 600*time.Millisecond)

	if err == nil || repo != nil {
		t.Fatalf("openTaskRepository() = %v, %v; want nil repository and an error", repo, err)
	}
	if !strings.Contains(err.Error(), "database") {
		t.Errorf("error = %q, want it to say the database could not be reached", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Errorf("gave up after %s, want about the 600ms window", elapsed)
	}
}

func TestOpenTaskRepository_InvalidDatabaseURL_ReturnsErrorWithoutRetrying(t *testing.T) {
	t.Parallel()
	started := time.Now()

	_, _, err := openTaskRepository(context.Background(), envWith("://not a url"), time.Minute)

	if err == nil {
		t.Fatal("openTaskRepository() error = nil, want an error")
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Errorf("took %s, want an immediate failure for a malformed URL", elapsed)
	}
}

func TestOpenTaskRepository_MigrationFails_ReturnsErrorAndNoRepository(t *testing.T) {
	t.Parallel()
	dsn := pg.NewDatabase(t)
	tamperWithAppliedMigration(t, dsn)

	repo, _, err := openTaskRepository(context.Background(), envWith(dsn), 5*time.Second)

	if err == nil || repo != nil {
		t.Fatalf("openTaskRepository() = %v, %v; want nil repository and an error", repo, err)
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

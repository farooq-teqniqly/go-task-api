package postgres_test

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
)

// Tasks stored under an owner the caller merely named cannot be matched to a signed-in user.
func TestMigrations_TasksFromBeforeSignIn_AreDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sql.Open("pgx", server.NewDatabase(t))
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	const first = "0001_create_tasks.sql"
	body, err := fs.ReadFile(postgres.Migrations(), first)
	if err != nil {
		t.Fatalf("reading %s: %v", first, err)
	}
	if err := migrate.Apply(ctx, db, postgres.Schema, fstest.MapFS{first: {Data: body}}); err != nil {
		t.Fatalf("applying %s: %v", first, err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO task_management.tasks (id, title, status, owner_id, created_at, updated_at) "+
		"VALUES ('TASK-7K2QXM9PZT', 't', 'open', 'USER-7K2QXM9PZT', now(), now())"); err != nil {
		t.Fatalf("inserting a task: %v", err)
	}

	if err := migrate.Apply(ctx, db, postgres.Schema, postgres.Migrations()); err != nil {
		t.Fatalf("applying all migrations: %v", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM task_management.tasks").Scan(&count); err != nil {
		t.Fatalf("counting tasks: %v", err)
	}
	if count != 0 {
		t.Errorf("tasks after migrating = %d, want 0", count)
	}
}

func TestMigrations_TasksTable_RejectsRowsThatBreakAConstraint(t *testing.T) {
	t.Parallel()
	const insert = "INSERT INTO task_management.tasks (id, title, status, owner_id, created_at, updated_at) " +
		"VALUES ($1, $2, $3, $4, '2026-12-07T09:00:00Z', $5)"
	const (
		goodID    = "TASK-7K2QXM9PZT"
		goodOwner = "USER-7K2QXM9PZT"
		goodTime  = "2026-12-07T09:00:00Z"
	)

	tests := []struct {
		name                       string
		id, title, status, ownerID string
		updatedAt                  string
	}{
		{"id with wrong prefix", "USER-7K2QXM9PZT", "t", "open", goodOwner, goodTime},
		{"id with excluded Crockford letter", "TASK-7K2QXM9PZU", "t", "open", goodOwner, goodTime},
		{"lowercase id", "task-7k2qxm9pzt", "t", "open", goodOwner, goodTime},
		{"short id", "TASK-7K2QXM9PZ", "t", "open", goodOwner, goodTime},
		{"owner with wrong prefix", goodID, "t", "open", "TASK-7K2QXM9PZT", goodTime},
		{"unknown status", goodID, "t", "pending", goodOwner, goodTime},
		{"empty title", goodID, "", "open", goodOwner, goodTime},
		{"whitespace-only title", goodID, "   ", "open", goodOwner, goodTime},
		{"title with leading space", goodID, " t", "open", goodOwner, goodTime},
		{"title with trailing space", goodID, "t ", "open", goodOwner, goodTime},
		{"title with control character", goodID, "a\x01b", "open", goodOwner, goodTime},
		{"title with newline", goodID, "a\nb", "open", goodOwner, goodTime},
		{"title with delete character", goodID, "a\x7fb", "open", goodOwner, goodTime},
		{"title with C1 control character", goodID, "a\u0085b", "open", goodOwner, goodTime},
		{"update before creation", goodID, "t", "open", goodOwner, "2026-12-07T08:59:59Z"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)

			_, err := pool.Exec(context.Background(), insert, tc.id, tc.title, tc.status, tc.ownerID, tc.updatedAt)

			if err == nil {
				t.Fatal("insert succeeded, want a constraint violation")
			}
		})
	}
}

func TestMigrations_TasksTable_HasOwnerSeqIndex(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	var def string

	err := pool.QueryRow(context.Background(),
		"SELECT indexdef FROM pg_indexes WHERE schemaname = 'task_management' AND tablename = 'tasks' AND indexname = 'tasks_owner_id_seq_idx'").
		Scan(&def)

	if err != nil {
		t.Fatalf("reading index: %v", err)
	}
	if want := "(owner_id, seq)"; !strings.Contains(def, want) {
		t.Errorf("indexdef = %q, want it to contain %q", def, want)
	}
}

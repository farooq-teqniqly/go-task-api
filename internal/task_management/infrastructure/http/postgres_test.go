package http_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var template *testsupport.Template

func TestMain(m *testing.M) {
	os.Exit(testsupport.RunMain(m, func(pg *testsupport.Postgres) {
		var err error
		template, err = pg.NewTemplate(context.Background(), func(ctx context.Context, db *sql.DB) error {
			return migrate.Apply(ctx, db, postgres.Schema, postgres.Migrations())
		})
		if err != nil {
			panic(err) // a template that cannot be built leaves nothing to test against
		}
	}))
}

// newPostgresRepo returns a repository over its own migrated database, dropped when t finishes.
func newPostgresRepo(t *testing.T) *postgres.TaskRepository {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), template.NewDatabase(t))
	if err != nil {
		t.Fatalf("opening pool: %v", err)
	}
	t.Cleanup(pool.Close)

	return postgres.NewTaskRepository(pool)
}

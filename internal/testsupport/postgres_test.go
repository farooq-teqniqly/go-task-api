package testsupport_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var pg *testsupport.Postgres

func TestMain(m *testing.M) {
	os.Exit(testsupport.RunMain(m, func(p *testsupport.Postgres) { pg = p }))
}

func openDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return db
}

func TestNewDatabase_ValidCall_ReturnsReachableDatabase(t *testing.T) {
	t.Parallel()
	dsn := pg.NewDatabase(t)

	db := openDB(t, dsn)
	err := db.PingContext(context.Background())

	if err != nil {
		t.Fatalf("pinging database: %v", err)
	}
}

func TestNewDatabase_TwoTests_AreIsolated(t *testing.T) {
	t.Parallel()
	first := openDB(t, pg.NewDatabase(t))
	second := openDB(t, pg.NewDatabase(t))
	ctx := context.Background()

	if _, err := first.ExecContext(ctx, "CREATE TABLE marker (id int)"); err != nil {
		t.Fatalf("creating table in first database: %v", err)
	}
	var found bool
	err := second.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'marker')").Scan(&found)

	if err != nil {
		t.Fatalf("querying second database: %v", err)
	}
	if found {
		t.Error("table created in the first database is visible in the second")
	}
}

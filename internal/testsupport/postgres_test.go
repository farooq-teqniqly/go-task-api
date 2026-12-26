package testsupport_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

type recordingTB struct {
	testing.TB
	cleanups []func()
	errors   []string
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }

func (r *recordingTB) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func TestNewDatabase_DroppedTwice_ReportsError(t *testing.T) {
	t.Parallel()
	rec := &recordingTB{}
	_ = pg.NewDatabase(rec)

	for range 2 {
		for _, f := range rec.cleanups {
			f()
		}
	}

	if len(rec.errors) != 1 {
		t.Errorf("reported errors = %v, want exactly one from the second drop", rec.errors)
	}
}

func TestTemplate_Clones_ShareTemplateContentAndAreIsolated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tpl, err := pg.NewTemplate(ctx, func(ctx context.Context, db *sql.DB) error {
		_, err := db.ExecContext(ctx, "CREATE TABLE marker (id int); INSERT INTO marker VALUES (1)")

		return err
	})
	if err != nil {
		t.Fatalf("creating template: %v", err)
	}
	first := openDB(t, tpl.NewDatabase(t))
	second := openDB(t, tpl.NewDatabase(t))

	if _, err := first.ExecContext(ctx, "INSERT INTO marker VALUES (2)"); err != nil {
		t.Fatalf("inserting into first clone: %v", err)
	}
	var inFirst, inSecond int
	err1 := first.QueryRowContext(ctx, "SELECT count(*) FROM marker").Scan(&inFirst)
	err2 := second.QueryRowContext(ctx, "SELECT count(*) FROM marker").Scan(&inSecond)

	if err1 != nil || err2 != nil {
		t.Fatalf("counting rows: %v, %v", err1, err2)
	}
	if inFirst != 2 || inSecond != 1 {
		t.Errorf("rows = %d and %d, want 2 (template row plus insert) and 1 (template row only)", inFirst, inSecond)
	}
}

func TestNewTemplate_PrepareFails_ReturnsError(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")

	tpl, err := pg.NewTemplate(context.Background(), func(context.Context, *sql.DB) error { return errBoom })

	if !errors.Is(err, errBoom) {
		t.Errorf("error = %v, want one wrapping %v", err, errBoom)
	}
	if tpl != nil {
		t.Error("NewTemplate returned a template alongside an error")
	}
}

func TestNewTemplate_PrepareFailsAfterCancel_DropsTemplateDatabase(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	var name string

	_, err := pg.NewTemplate(ctx, func(ctx context.Context, db *sql.DB) error {
		if err := db.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil {
			return err
		}
		cancel()

		return ctx.Err()
	})

	if err == nil {
		t.Fatal("NewTemplate succeeded, want error")
	}
	var remaining int
	admin := openDB(t, pg.NewDatabase(t))
	queryErr := admin.QueryRowContext(context.Background(),
		"SELECT count(*) FROM pg_database WHERE datname = $1", name).Scan(&remaining)
	if queryErr != nil {
		t.Fatalf("querying pg_database: %v", queryErr)
	}
	if remaining != 0 {
		t.Errorf("template database %s still exists after failed preparation", name)
	}
}

package migrate_test

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var pg *testsupport.Postgres

func TestMain(m *testing.M) {
	os.Exit(testsupport.RunMain(m, func(p *testsupport.Postgres) { pg = p }))
}

func openDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("pgx", pg.NewDatabase(t))
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return db
}

func count(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}

	return n
}

const (
	createItems = "CREATE TABLE items (id int);"
	seedItem    = "INSERT INTO items VALUES (1);"
)

func TestApply_RunTwice_AppliesEachVersionOnce(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	files := fstest.MapFS{
		"0001_create_items.sql": {Data: []byte(createItems)},
		"0002_seed_item.sql":    {Data: []byte(seedItem)},
	}
	ctx := context.Background()

	err1 := migrate.Apply(ctx, db, "tasks", files)
	err2 := migrate.Apply(ctx, db, "tasks", files)

	if err1 != nil || err2 != nil {
		t.Fatalf("Apply errors = %v, %v; want none", err1, err2)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.items"); got != 1 {
		t.Errorf("rows in tasks.items = %d, want 1", got)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.schema_migrations"); got != 2 {
		t.Errorf("recorded versions = %d, want 2", got)
	}
}

func TestApply_NewVersionAdded_AppliesOnlyPending(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	ctx := context.Background()
	first := fstest.MapFS{
		"0001_create_items.sql": {Data: []byte(createItems + seedItem)},
	}
	both := fstest.MapFS{
		"0001_create_items.sql": {Data: []byte(createItems + seedItem)},
		"0002_seed_item.sql":    {Data: []byte(seedItem)},
	}

	err1 := migrate.Apply(ctx, db, "tasks", first)
	err2 := migrate.Apply(ctx, db, "tasks", both)

	if err1 != nil || err2 != nil {
		t.Fatalf("Apply errors = %v, %v; want none", err1, err2)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.items"); got != 2 {
		t.Errorf("rows in tasks.items = %d, want 2 (version 1 must not rerun)", got)
	}
}

func TestApply_ConcurrentRunners_ApplyEachVersionOnce(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	files := fstest.MapFS{
		"0001_create_items.sql": {Data: []byte(createItems)},
		"0002_seed_item.sql":    {Data: []byte(seedItem)},
	}
	const runners = 8
	errs := make(chan error, runners)

	for range runners {
		go func() { errs <- migrate.Apply(context.Background(), db, "tasks", files) }()
	}

	for range runners {
		if err := <-errs; err != nil {
			t.Errorf("Apply: %v", err)
		}
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.items"); got != 1 {
		t.Errorf("rows in tasks.items = %d, want 1", got)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.schema_migrations"); got != 2 {
		t.Errorf("recorded versions = %d, want 2", got)
	}
}

func TestApply_TwoSchemas_KeepSeparateVersionTables(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	ctx := context.Background()
	tasksFiles := fstest.MapFS{"0001_a.sql": {Data: []byte(createItems)}}
	usersFiles := fstest.MapFS{
		"0001_a.sql": {Data: []byte(createItems)},
		"0002_b.sql": {Data: []byte(seedItem)},
	}

	err1 := migrate.Apply(ctx, db, "tasks", tasksFiles)
	err2 := migrate.Apply(ctx, db, "users", usersFiles)

	if err1 != nil || err2 != nil {
		t.Fatalf("Apply errors = %v, %v; want none", err1, err2)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.schema_migrations"); got != 1 {
		t.Errorf("tasks versions = %d, want 1", got)
	}
	if got := count(t, db, "SELECT count(*) FROM users.schema_migrations"); got != 2 {
		t.Errorf("users versions = %d, want 2", got)
	}
	if got := count(t, db, "SELECT count(*) FROM information_schema.tables "+
		"WHERE table_name = 'schema_migrations' AND table_schema NOT IN ('tasks', 'users')"); got != 0 {
		t.Errorf("version tables outside the context schemas = %d, want 0", got)
	}
}

func TestApply_FailingVersion_NamesVersionAndKeepsEarlierOnes(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	files := fstest.MapFS{
		"0001_create_items.sql": {Data: []byte(createItems)},
		"0002_broken.sql":       {Data: []byte("INSERT INTO items VALUES (1); SELECT * FROM nowhere;")},
		"0003_seed_item.sql":    {Data: []byte(seedItem)},
	}

	err := migrate.Apply(context.Background(), db, "tasks", files)

	if err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("Apply error = %v, want one naming version 2", err)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.schema_migrations"); got != 1 {
		t.Errorf("recorded versions = %d, want 1", got)
	}
	if got := count(t, db, "SELECT count(*) FROM tasks.items"); got != 0 {
		t.Errorf("rows in tasks.items = %d, want 0 (failed version must roll back)", got)
	}
}

func TestApply_InvalidInput_ReturnsError(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	sqlFile := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

	tests := []struct {
		name   string
		schema string
		files  fstest.MapFS
	}{
		{"empty schema", "", fstest.MapFS{"0001_a.sql": sqlFile(createItems)}},
		{"schema with quote", `a"b`, fstest.MapFS{"0001_a.sql": sqlFile(createItems)}},
		{"schema over 63 bytes", strings.Repeat("a", 64), fstest.MapFS{"0001_a.sql": sqlFile(createItems)}},
		{"file without version", "tasks", fstest.MapFS{"create_items.sql": sqlFile(createItems)}},
		{"zero version", "tasks", fstest.MapFS{"0000_a.sql": sqlFile(createItems)}},
		{"duplicate version", "tasks", fstest.MapFS{
			"0001_a.sql": sqlFile(createItems), "0001_b.sql": sqlFile(seedItem)}},
		{"no migrations", "tasks", fstest.MapFS{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := migrate.Apply(context.Background(), db, tt.schema, tt.files)

			if err == nil {
				t.Error("Apply succeeded, want error")
			}
		})
	}
}

func TestApply_CanceledContext_ReturnsError(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := migrate.Apply(ctx, db, "tasks", fstest.MapFS{"0001_a.sql": {Data: []byte(createItems)}})

	if err == nil {
		t.Error("Apply succeeded with a canceled context, want error")
	}
}

func TestApply_AppliedFileChanged_ReturnsErrorNamingVersion(t *testing.T) {
	t.Parallel()
	original := fstest.MapFS{"0001_create_items.sql": {Data: []byte(createItems)}}

	tests := []struct {
		name    string
		changed fstest.MapFS
	}{
		{"edited", fstest.MapFS{"0001_create_items.sql": {Data: []byte("CREATE TABLE items (id bigint);")}}},
		{"renamed", fstest.MapFS{"0001_make_items.sql": {Data: []byte(createItems)}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := openDB(t)
			ctx := context.Background()
			if err := migrate.Apply(ctx, db, "tasks", original); err != nil {
				t.Fatalf("first Apply: %v", err)
			}

			err := migrate.Apply(ctx, db, "tasks", tt.changed)

			if err == nil || !strings.Contains(err.Error(), "version 1") {
				t.Errorf("Apply error = %v, want one naming version 1", err)
			}
		})
	}
}

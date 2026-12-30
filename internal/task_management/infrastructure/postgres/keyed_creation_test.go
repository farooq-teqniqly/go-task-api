package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
)

func creationOf(t *testing.T, key, title string) domain.KeyedCreation {
	t.Helper()
	k, err := domain.NewIdempotencyKey(key)
	if err != nil {
		t.Fatalf("NewIdempotencyKey: %v", err)
	}
	task := newTask(t, ownerA, title)

	return domain.KeyedCreation{
		Key:     k,
		Request: domain.NewRequestFingerprint(title, nil),
		New:     func(context.Context) (*domain.Task, error) { return task, nil },
	}
}

func mustAddOnce(t *testing.T, repo *postgres.TaskRepository, creation domain.KeyedCreation) domain.KeyedOutcome {
	t.Helper()
	outcome, err := repo.AddOnce(context.Background(), creation, newAttempt(domain.CreateAction))
	if err != nil {
		t.Fatalf("AddOnce() error = %v", err)
	}

	return outcome
}

func column(t *testing.T, pool *pgxpool.Pool, query string) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), query)
	if err != nil {
		t.Fatalf("querying: %v", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("querying: %v", err)
	}

	return got
}

// rejectOutcome makes the database refuse audit entries with the given outcome.
func rejectOutcome(t *testing.T, pool *pgxpool.Pool, outcome string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), "ALTER TABLE "+postgres.Schema+
		".audit_entries ADD CONSTRAINT rejected CHECK (outcome <> '"+outcome+"') NOT VALID")
	if err != nil {
		t.Fatalf("adding the constraint: %v", err)
	}
}

func TestTaskRepository_AddOnce_Replay_AuditsTheOriginalTaskAndOwner(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewTaskRepository(pool)
	created, ok := mustAddOnce(t, repo, creationOf(t, "k1", "a")).(domain.Created)
	if !ok {
		t.Fatal("first AddOnce() did not create")
	}

	outcome := mustAddOnce(t, repo, creationOf(t, "k1", "a"))

	if replay, ok := outcome.(domain.Replayed); !ok || *replay.Task != *created.Task {
		t.Errorf("outcome = %#v, want a replay of %#v", outcome, created.Task)
	}
	got := column(t, pool, "SELECT concat_ws(' ', action, outcome, task_id, task_owner_id) FROM "+
		postgres.Schema+".audit_entries ORDER BY id")
	id := created.Task.ID().String()
	want := []string{"create success " + id + " " + ownerA, "create replayed " + id + " " + ownerA}
	if !slices.Equal(got, want) {
		t.Errorf("audit = %v, want %v", got, want)
	}
}

func TestTaskRepository_AddOnce_ReplayThatCannotBeAudited_ReturnsAuditErrorAndNoTask(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewTaskRepository(pool)
	mustAddOnce(t, repo, creationOf(t, "k1", "a"))
	rejectOutcome(t, pool, "replayed")

	outcome, err := repo.AddOnce(context.Background(), creationOf(t, "k1", "a"), newAttempt(domain.CreateAction))

	var auditErr *domain.AuditError
	if !errors.As(err, &auditErr) || auditErr.TaskID.IsZero() || outcome != nil {
		t.Errorf("AddOnce() = %v, %v, want no outcome and an *AuditError naming the task", outcome, err)
	}
}

func TestTaskRepository_AddOnce_TransactionFails_LeavesNothingBehind(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewTaskRepository(pool)
	rejectOutcome(t, pool, "success")

	_, err := repo.AddOnce(context.Background(), creationOf(t, "k1", "a"), newAttempt(domain.CreateAction))

	var auditErr *domain.AuditError
	if !errors.As(err, &auditErr) {
		t.Errorf("AddOnce() error = %v, want an *AuditError", err)
	}
	for _, table := range []string{"tasks", "idempotency_keys", "audit_entries"} {
		if got := column(t, pool, "SELECT count(*)::text FROM "+postgres.Schema+"."+table); got[0] != "0" {
			t.Errorf("%s has %s rows, want none", table, got[0])
		}
	}
}

func TestTaskRepository_AddOnce_IncompleteCreation_ReturnsErrIdempotencyKeyRequired(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		spoil func(*domain.KeyedCreation)
	}{
		{"no key", func(c *domain.KeyedCreation) { c.Key = domain.IdempotencyKey{} }},
		{"no request", func(c *domain.KeyedCreation) { c.Request = domain.RequestFingerprint{} }},
		{"no task maker", func(c *domain.KeyedCreation) { c.New = nil }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			creation := creationOf(t, "k1", "a")
			tt.spoil(&creation)

			_, err := repo.AddOnce(context.Background(), creation, newAttempt(domain.CreateAction))

			if !errors.Is(err, domain.ErrIdempotencyKeyRequired) {
				t.Errorf("error = %v, want %v", err, domain.ErrIdempotencyKeyRequired)
			}
		})
	}
}

// New may use the pool, as the check that a named owner is known does.
func TestTaskRepository_AddOnce_NewUsesThePoolUnderLoad_DoesNotDeadlock(t *testing.T) {
	t.Parallel()
	config := openPool(t).Config()
	config.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("opening pool: %v", err)
	}
	t.Cleanup(pool.Close)
	repo := postgres.NewTaskRepository(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errs := make(chan error)
	for _, key := range []string{"k1", "k2", "k3", "k4"} {
		creation := creationOf(t, key, "a")
		task, _ := creation.New(ctx)
		creation.New = func(ctx context.Context) (*domain.Task, error) {
			time.Sleep(50 * time.Millisecond)
			return task, pool.Ping(ctx)
		}
		go func() {
			_, err := repo.AddOnce(ctx, creation, newAttempt(domain.CreateAction))
			errs <- err
		}()
	}

	for range 4 {
		if err := <-errs; err != nil {
			t.Errorf("AddOnce() error = %v", err)
		}
	}
}

func TestTaskRepository_DeleteExpiredKeys_DeletesOnlyExpiredKeys(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewTaskRepository(pool)
	mustAddOnce(t, repo, creationOf(t, "old", "a"))
	mustAddOnce(t, repo, creationOf(t, "new", "a"))
	_, err := pool.Exec(context.Background(), "UPDATE "+postgres.Schema+
		".idempotency_keys SET created_at = created_at + interval '1 second' WHERE key = 'new'")
	if err != nil {
		t.Fatalf("aging the keys: %v", err)
	}

	// newTask stamps the tasks with createdAt.
	err = repo.DeleteExpiredKeys(context.Background(), createdAt.Add(domain.IdempotencyKeyLifetime))

	if err != nil {
		t.Fatalf("DeleteExpiredKeys() error = %v", err)
	}
	if got := column(t, pool, "SELECT key FROM "+postgres.Schema+".idempotency_keys"); !slices.Equal(got, []string{"new"}) {
		t.Errorf("keys = %v, want only new", got)
	}
}

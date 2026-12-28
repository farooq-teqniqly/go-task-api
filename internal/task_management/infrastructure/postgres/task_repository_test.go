package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/migrate"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/postgres"
	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var (
	server   *testsupport.Postgres
	template *testsupport.Template
)

func TestMain(m *testing.M) {
	os.Exit(testsupport.RunMain(m, func(pg *testsupport.Postgres) {
		server = pg
		var err error
		template, err = pg.NewTemplate(context.Background(), func(ctx context.Context, db *sql.DB) error {
			return migrate.Apply(ctx, db, postgres.Schema, postgres.Migrations())
		})
		if err != nil {
			panic(err) // a template that cannot be built leaves nothing to test against
		}
	}))
}

var (
	createdAt   = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	completedAt = createdAt.Add(time.Hour)
	laterAt     = completedAt.Add(time.Hour)
)

// anAttempt is what the tests that do not look at the audit write with.
var (
	anAttempt = newAttempt(domain.CompleteAction)
	// aListAttempt is for listing: the audit accepts an entry without a task only then.
	aListAttempt = newAttempt(domain.ListAction)
)

func newAttempt(action domain.Action) domain.Attempt {
	id, idErr := domain.ParseOwnerID(ownerA)
	email, emailErr := domain.NewEmail("ada@example.com")
	role, roleErr := domain.ParseRole("subscriber")
	caller, callerErr := domain.NewCaller(id, email, role)
	attempt, err := domain.NewAttempt(caller, action, createdAt)
	if err := errors.Join(idErr, emailErr, roleErr, callerErr, err); err != nil {
		panic(err) // the arguments are constants, so a failure is a broken test
	}
	return attempt
}

const (
	ownerA = "USER-7K2QXM9PZT"
	ownerB = "USER-8M3RYN0QAV"
)

func openPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), template.NewDatabase(t))
	if err != nil {
		t.Fatalf("opening pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newRepo(t *testing.T) *postgres.TaskRepository {
	t.Helper()
	return postgres.NewTaskRepository(openPool(t))
}

func mustTitle(t *testing.T, s string) domain.Title {
	t.Helper()
	title, err := domain.NewTitle(s)
	if err != nil {
		t.Fatalf("NewTitle(%q) returned error %v", s, err)
	}
	return title
}

func mustOwnerID(t *testing.T, s string) domain.OwnerID {
	t.Helper()
	id, err := domain.ParseOwnerID(s)
	if err != nil {
		t.Fatalf("ParseOwnerID(%q) returned error %v", s, err)
	}
	return id
}

func newTask(t *testing.T, owner, title string) *domain.Task {
	t.Helper()
	task, err := domain.NewTask(mustTitle(t, title), mustOwnerID(t, owner), createdAt)
	if err != nil {
		t.Fatalf("NewTask(%q) returned error %v", title, err)
	}
	return task
}

func mustAdd(t *testing.T, repo *postgres.TaskRepository, owner, title string) *domain.Task {
	t.Helper()
	task := newTask(t, owner, title)
	if err := repo.Add(context.Background(), task, anAttempt); err != nil {
		t.Fatalf("Add(%q) returned error %v", title, err)
	}
	return task
}

func mustSave(t *testing.T, repo *postgres.TaskRepository, task *domain.Task) {
	t.Helper()
	if err := repo.Save(context.Background(), task, anAttempt); err != nil {
		t.Fatalf("Save(%v) returned error %v", task.ID(), err)
	}
}

func mustGet(t *testing.T, repo *postgres.TaskRepository, owner domain.OwnerID, id domain.TaskID) *domain.Task {
	t.Helper()
	task, err := repo.GetForChange(context.Background(), domain.OwnedBy(owner), id, anAttempt)
	if err != nil {
		t.Fatalf("GetForChange(%v) returned error %v", id, err)
	}
	return task
}

func mustDelete(t *testing.T, repo *postgres.TaskRepository, owner domain.OwnerID, id domain.TaskID) {
	t.Helper()
	if err := repo.Delete(context.Background(), domain.OwnedBy(owner), id, anAttempt); err != nil {
		t.Fatalf("Delete(%v) returned error %v", id, err)
	}
}

func mustList(t *testing.T, repo *postgres.TaskRepository, owner domain.OwnerID) []*domain.Task {
	t.Helper()
	tasks, err := repo.List(context.Background(), domain.OwnedBy(owner), aListAttempt)
	if err != nil {
		t.Fatalf("List returned error %v", err)
	}
	return tasks
}

func assertIDs(t *testing.T, got []*domain.Task, want ...*domain.Task) {
	t.Helper()
	ids := func(tasks []*domain.Task) []domain.TaskID {
		out := make([]domain.TaskID, len(tasks))
		for i, task := range tasks {
			out[i] = task.ID()
		}
		return out
	}
	if gotIDs, wantIDs := ids(got), ids(want); !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("task ids = %v, want %v", gotIDs, wantIDs)
	}
}

func TestTaskRepository_Add_ValidTask_StoresIt(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := newTask(t, ownerA, "Buy milk")
	owner := mustOwnerID(t, ownerA)

	err := repo.Add(context.Background(), task, anAttempt)

	if err != nil {
		t.Fatalf("Add returned error %v", err)
	}
	stored := mustGet(t, repo, owner, task.ID())
	if stored.ID() != task.ID() || stored.Title() != task.Title() || stored.OwnerID() != owner || stored.Status() != domain.Open {
		t.Errorf("stored task = (%v, %v, %v, %v), want (%v, %v, %v, Open)",
			stored.ID(), stored.Title(), stored.OwnerID(), stored.Status(), task.ID(), task.Title(), owner)
	}
	if !stored.CreatedAt().Equal(createdAt) || !stored.UpdatedAt().Equal(createdAt) {
		t.Errorf("stored times = (%v, %v), want both %v", stored.CreatedAt(), stored.UpdatedAt(), createdAt)
	}
}

func TestTaskRepository_Add_DuplicateID_ReturnsErrDuplicateTaskAndKeepsStoredTask(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := mustAdd(t, repo, ownerA, "Buy milk")
	changed := *task
	changed.Complete(completedAt)

	err := repo.Add(context.Background(), &changed, anAttempt)

	if !errors.Is(err, domain.ErrDuplicateTask) {
		t.Fatalf("Add error = %v, want %v", err, domain.ErrDuplicateTask)
	}
	owner := mustOwnerID(t, ownerA)
	if got := mustGet(t, repo, owner, task.ID()); got.Status() != domain.Open {
		t.Errorf("stored Status() = %v, want Open", got.Status())
	}
	assertIDs(t, mustList(t, repo, owner), task)
}

func TestTaskRepository_Add_DuplicateIDOfAnotherOwner_ReturnsErrDuplicateTask(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	task := mustAdd(t, repo, ownerA, "Buy milk")
	stolen, err := domain.RestoreTask(domain.StoredTask{
		ID: task.ID(), Title: task.Title(), Status: domain.Open,
		OwnerID: mustOwnerID(t, ownerB), CreatedAt: createdAt, UpdatedAt: createdAt,
	})
	if err != nil {
		t.Fatalf("RestoreTask returned error %v", err)
	}

	err = repo.Add(context.Background(), stolen, anAttempt)

	if !errors.Is(err, domain.ErrDuplicateTask) {
		t.Fatalf("Add error = %v, want %v", err, domain.ErrDuplicateTask)
	}
	assertIDs(t, mustList(t, repo, mustOwnerID(t, ownerA)), task)
}

func TestTaskRepository_AddAndSave_MissingTask_ReturnsErrTaskRequiredAndStoresNothing(t *testing.T) {
	t.Parallel()

	tasks := []struct {
		name string
		task *domain.Task
	}{
		{name: "nil task", task: nil},
		{name: "zero-value task", task: &domain.Task{}},
	}
	calls := []struct {
		name string
		call func(*postgres.TaskRepository, *domain.Task) error
	}{
		{name: "Add", call: func(repo *postgres.TaskRepository, task *domain.Task) error {
			return repo.Add(context.Background(), task, anAttempt)
		}},
		{name: "Save", call: func(repo *postgres.TaskRepository, task *domain.Task) error {
			return repo.Save(context.Background(), task, anAttempt)
		}},
		{name: "RecordAttempt", call: func(repo *postgres.TaskRepository, task *domain.Task) error {
			return repo.RecordAttempt(context.Background(), task, anAttempt)
		}},
	}

	for _, c := range calls {
		for _, tc := range tasks {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				repo := newRepo(t)

				err := c.call(repo, tc.task)

				if !errors.Is(err, domain.ErrTaskRequired) {
					t.Fatalf("error = %v, want %v", err, domain.ErrTaskRequired)
				}
				if got := mustList(t, repo, mustOwnerID(t, ownerA)); len(got) != 0 {
					t.Errorf("List() has %d tasks, want 0", len(got))
				}
			})
		}
	}
}

func TestTaskRepository_DoneContext_ReturnsContextErrorWithoutTouchingStorage(t *testing.T) {
	t.Parallel()
	owner := mustOwnerID(t, ownerA)
	expired := func() (context.Context, context.CancelFunc) {
		return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	}
	cancelled := func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return ctx, cancel
	}

	contexts := []struct {
		name string
		make func() (context.Context, context.CancelFunc)
		want error
	}{
		{name: "cancelled", make: cancelled, want: context.Canceled},
		{name: "deadline exceeded", make: expired, want: context.DeadlineExceeded},
	}
	calls := []struct {
		name string
		call func(context.Context, *postgres.TaskRepository, *domain.Task) error
	}{
		{name: "Add", call: func(ctx context.Context, repo *postgres.TaskRepository, _ *domain.Task) error {
			return repo.Add(ctx, newTask(t, ownerA, "Other"), anAttempt)
		}},
		{name: "Save", call: func(ctx context.Context, repo *postgres.TaskRepository, existing *domain.Task) error {
			changed := *existing
			changed.Complete(completedAt)
			return repo.Save(ctx, &changed, anAttempt)
		}},
		{name: "Delete", call: func(ctx context.Context, repo *postgres.TaskRepository, existing *domain.Task) error {
			return repo.Delete(ctx, domain.OwnedBy(owner), existing.ID(), anAttempt)
		}},
		{name: "RecordAttempt", call: func(ctx context.Context, repo *postgres.TaskRepository, existing *domain.Task) error {
			return repo.RecordAttempt(ctx, existing, anAttempt)
		}},
		{name: "GetByID", call: func(ctx context.Context, repo *postgres.TaskRepository, existing *domain.Task) error {
			_, err := repo.GetByID(ctx, domain.OwnedBy(owner), existing.ID(), anAttempt)
			return err
		}},
		{name: "GetForChange", call: func(ctx context.Context, repo *postgres.TaskRepository, existing *domain.Task) error {
			_, err := repo.GetForChange(ctx, domain.OwnedBy(owner), existing.ID(), anAttempt)
			return err
		}},
		{name: "RecordRefusal", call: func(ctx context.Context, repo *postgres.TaskRepository, _ *domain.Task) error {
			return repo.RecordRefusal(ctx, owner, anAttempt)
		}},
		{name: "List", call: func(ctx context.Context, repo *postgres.TaskRepository, _ *domain.Task) error {
			_, err := repo.List(ctx, domain.OwnedBy(owner), aListAttempt)
			return err
		}},
	}

	for _, c := range contexts {
		for _, tc := range calls {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				repo := newRepo(t)
				existing := mustAdd(t, repo, ownerA, "Buy milk")
				ctx, cancel := c.make()
				defer cancel()

				err := tc.call(ctx, repo, existing)

				if !errors.Is(err, c.want) {
					t.Fatalf("error = %v, want %v", err, c.want)
				}
				assertIDs(t, mustList(t, repo, owner), existing)
				if got := mustGet(t, repo, owner, existing.ID()); got.Status() != domain.Open {
					t.Errorf("stored Status() = %v, want Open", got.Status())
				}
			})
		}
	}
}

func TestTaskRepository_UnknownID_ReturnsErrTaskNotFound(t *testing.T) {
	t.Parallel()
	owner := mustOwnerID(t, ownerA)

	repos := []struct {
		name    string
		prepare func(*testing.T, *postgres.TaskRepository) []*domain.Task
	}{
		{name: "empty repository", prepare: func(*testing.T, *postgres.TaskRepository) []*domain.Task { return nil }},
		{name: "repository with a task", prepare: func(t *testing.T, repo *postgres.TaskRepository) []*domain.Task {
			return []*domain.Task{mustAdd(t, repo, ownerA, "Buy milk")}
		}},
	}
	calls := []struct {
		name string
		call func(*testing.T, *postgres.TaskRepository) error
	}{
		{name: "Delete", call: func(_ *testing.T, repo *postgres.TaskRepository) error {
			return repo.Delete(context.Background(), domain.OwnedBy(owner), domain.NewTaskID(), anAttempt)
		}},
		{name: "GetByID", call: func(_ *testing.T, repo *postgres.TaskRepository) error {
			_, err := repo.GetByID(context.Background(), domain.OwnedBy(owner), domain.NewTaskID(), anAttempt)
			return err
		}},
		{name: "Save", call: func(t *testing.T, repo *postgres.TaskRepository) error {
			return repo.Save(context.Background(), newTask(t, ownerA, "Never added"), anAttempt)
		}},
	}

	for _, r := range repos {
		for _, c := range calls {
			t.Run(r.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				repo := newRepo(t)
				existing := r.prepare(t, repo)

				err := c.call(t, repo)

				if !errors.Is(err, domain.ErrTaskNotFound) {
					t.Fatalf("error = %v, want %v", err, domain.ErrTaskNotFound)
				}
				assertIDs(t, mustList(t, repo, owner), existing...)
			})
		}
	}
}

func TestTaskRepository_OtherOwnersTask_ReturnsErrTaskNotFoundAndKeepsTask(t *testing.T) {
	t.Parallel()
	other := mustOwnerID(t, ownerB)

	calls := []struct {
		name string
		call func(*postgres.TaskRepository, *domain.Task) error
	}{
		{name: "Delete", call: func(repo *postgres.TaskRepository, task *domain.Task) error {
			return repo.Delete(context.Background(), domain.OwnedBy(other), task.ID(), anAttempt)
		}},
		{name: "GetByID", call: func(repo *postgres.TaskRepository, task *domain.Task) error {
			_, err := repo.GetByID(context.Background(), domain.OwnedBy(other), task.ID(), anAttempt)
			return err
		}},
		{name: "Save", call: func(repo *postgres.TaskRepository, task *domain.Task) error {
			hijacked, err := domain.RestoreTask(domain.StoredTask{
				ID: task.ID(), Title: mustTitle(t, "Hijacked"), Status: domain.Done,
				OwnerID: other, CreatedAt: createdAt, UpdatedAt: completedAt,
			})
			if err != nil {
				return err
			}
			return repo.Save(context.Background(), hijacked, anAttempt)
		}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			task := mustAdd(t, repo, ownerA, "Buy milk")

			err := tc.call(repo, task)

			if !errors.Is(err, domain.ErrTaskNotFound) {
				t.Fatalf("error = %v, want %v", err, domain.ErrTaskNotFound)
			}
			got := mustGet(t, repo, mustOwnerID(t, ownerA), task.ID())
			if got.Title() != task.Title() || got.Status() != domain.Open {
				t.Errorf("stored task = (%v, %v), want (%v, Open)", got.Title(), got.Status(), task.Title())
			}
			if tasks := mustList(t, repo, other); len(tasks) != 0 {
				t.Errorf("other owner's List() has %d tasks, want 0", len(tasks))
			}
		})
	}
}

func TestTaskRepository_ZeroOwner_ReturnsErrOwnerIDRequired(t *testing.T) {
	t.Parallel()
	zero := domain.OwnerID{}

	calls := []struct {
		name string
		call func(*postgres.TaskRepository, domain.TaskID) error
	}{
		{name: "Delete", call: func(repo *postgres.TaskRepository, id domain.TaskID) error {
			return repo.Delete(context.Background(), domain.OwnedBy(zero), id, anAttempt)
		}},
		{name: "GetByID", call: func(repo *postgres.TaskRepository, id domain.TaskID) error {
			_, err := repo.GetByID(context.Background(), domain.OwnedBy(zero), id, anAttempt)
			return err
		}},
		{name: "RecordRefusal", call: func(repo *postgres.TaskRepository, _ domain.TaskID) error {
			return repo.RecordRefusal(context.Background(), zero, anAttempt)
		}},
		{name: "List", call: func(repo *postgres.TaskRepository, _ domain.TaskID) error {
			_, err := repo.List(context.Background(), domain.OwnedBy(zero), aListAttempt)
			return err
		}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			task := mustAdd(t, repo, ownerA, "Buy milk")

			err := tc.call(repo, task.ID())

			if !errors.Is(err, domain.ErrOwnerIDRequired) {
				t.Fatalf("error = %v, want %v", err, domain.ErrOwnerIDRequired)
			}
			assertIDs(t, mustList(t, repo, mustOwnerID(t, ownerA)), task)
		})
	}
}

func TestTaskRepository_CallerChangesTask_StoredTaskUnchanged(t *testing.T) {
	t.Parallel()
	owner := mustOwnerID(t, ownerA)

	tests := []struct {
		name  string
		fetch func(*testing.T, *postgres.TaskRepository) *domain.Task
	}{
		{name: "task passed to Add", fetch: func(t *testing.T, repo *postgres.TaskRepository) *domain.Task {
			return mustAdd(t, repo, ownerA, "Buy milk")
		}},
		{name: "task passed to Save", fetch: func(t *testing.T, repo *postgres.TaskRepository) *domain.Task {
			task := mustAdd(t, repo, ownerA, "Buy milk")
			mustSave(t, repo, task)
			return task
		}},
		{name: "task returned by GetByID", fetch: func(t *testing.T, repo *postgres.TaskRepository) *domain.Task {
			task := mustAdd(t, repo, ownerA, "Buy milk")
			return mustGet(t, repo, owner, task.ID())
		}},
		{name: "task returned by List", fetch: func(t *testing.T, repo *postgres.TaskRepository) *domain.Task {
			mustAdd(t, repo, ownerA, "Buy milk")
			return mustList(t, repo, owner)[0]
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			held := tc.fetch(t, repo)

			held.Complete(completedAt)

			stored := mustGet(t, repo, owner, held.ID())
			if stored.Status() != domain.Open || !stored.UpdatedAt().Equal(createdAt) {
				t.Errorf("stored task = (%v, %v), want (Open, %v)", stored.Status(), stored.UpdatedAt(), createdAt)
			}
		})
	}
}

func TestTaskRepository_Delete_ExistingTask_RemovesOnlyThatTask(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	owner := mustOwnerID(t, ownerA)
	first := mustAdd(t, repo, ownerA, "First")
	second := mustAdd(t, repo, ownerA, "Second")
	third := mustAdd(t, repo, ownerA, "Third")

	err := repo.Delete(context.Background(), domain.OwnedBy(owner), second.ID(), anAttempt)

	if err != nil {
		t.Fatalf("Delete returned error %v", err)
	}
	if _, err := repo.GetByID(context.Background(), domain.OwnedBy(owner), second.ID(), anAttempt); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Errorf("GetByID(deleted) error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	assertIDs(t, mustList(t, repo, owner), first, third)
	if got := mustGet(t, repo, owner, third.ID()); got.Title() != third.Title() {
		t.Errorf("GetByID(third) Title() = %v, want %v", got.Title(), third.Title())
	}
}

func TestTaskRepository_List_NoTasksForOwner_ReturnsEmptySlice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		seed func(*testing.T, *postgres.TaskRepository)
	}{
		{name: "empty repository", seed: func(*testing.T, *postgres.TaskRepository) {}},
		{name: "only another owner has tasks", seed: func(t *testing.T, repo *postgres.TaskRepository) {
			mustAdd(t, repo, ownerB, "Not yours")
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			tc.seed(t, repo)

			got, err := repo.List(context.Background(), domain.OwnedBy(mustOwnerID(t, ownerA)), aListAttempt)

			if err != nil {
				t.Fatalf("List returned error %v", err)
			}
			if got == nil || len(got) != 0 {
				t.Fatalf("List() = %#v, want an empty non-nil slice", got)
			}
		})
	}
}

func TestTaskRepository_List_SeveralOwners_ReturnsOnlyThatOwnersTasksInInsertionOrder(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	first := mustAdd(t, repo, ownerA, "First")
	otherFirst := mustAdd(t, repo, ownerB, "Other first")
	second := mustAdd(t, repo, ownerA, "Second")
	otherSecond := mustAdd(t, repo, ownerB, "Other second")
	third := mustAdd(t, repo, ownerA, "Third")

	gotA := mustList(t, repo, mustOwnerID(t, ownerA))
	gotB := mustList(t, repo, mustOwnerID(t, ownerB))

	assertIDs(t, gotA, first, second, third)
	assertIDs(t, gotB, otherFirst, otherSecond)
}

func TestTaskRepository_Save_ChangedStatus_StoresIt(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	owner := mustOwnerID(t, ownerA)
	task := mustAdd(t, repo, ownerA, "Buy milk")

	tests := []struct {
		name          string
		change        func(*domain.Task)
		wantStatus    domain.Status
		wantUpdatedAt time.Time
	}{
		{name: "complete", change: func(task *domain.Task) { task.Complete(completedAt) }, wantStatus: domain.Done, wantUpdatedAt: completedAt},
		{name: "reopen", change: func(task *domain.Task) { task.Reopen(laterAt) }, wantStatus: domain.Open, wantUpdatedAt: laterAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.change(task)

			err := repo.Save(context.Background(), task, anAttempt)

			if err != nil {
				t.Fatalf("Save returned error %v", err)
			}
			stored := mustGet(t, repo, owner, task.ID())
			if stored.Status() != tc.wantStatus || !stored.UpdatedAt().Equal(tc.wantUpdatedAt) {
				t.Errorf("stored task = (%v, %v), want (%v, %v)", stored.Status(), stored.UpdatedAt(), tc.wantStatus, tc.wantUpdatedAt)
			}
		})
	}
}

func TestTaskRepository_Save_StaleCopy_LastWriteWins(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	owner := mustOwnerID(t, ownerA)
	task := mustAdd(t, repo, ownerA, "Buy milk")
	first, second := mustGet(t, repo, owner, task.ID()), mustGet(t, repo, owner, task.ID())
	first.Complete(completedAt)
	mustSave(t, repo, first)

	err := repo.Save(context.Background(), second, anAttempt)

	if err != nil {
		t.Fatalf("Save returned error %v", err)
	}
	if got := mustGet(t, repo, owner, task.ID()); got.Status() != domain.Open {
		t.Errorf("stored Status() = %v, want Open", got.Status())
	}
}

func TestTaskRepository_Save_ExistingTask_KeepsInsertionOrder(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	first := mustAdd(t, repo, ownerA, "First")
	second := mustAdd(t, repo, ownerA, "Second")
	first.Complete(completedAt)

	mustSave(t, repo, first)

	assertIDs(t, mustList(t, repo, mustOwnerID(t, ownerA)), first, second)
}

func TestTaskRepository_Save_DeletedTask_ReturnsErrTaskNotFoundAndDoesNotResurrectIt(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	owner := mustOwnerID(t, ownerA)
	task := mustAdd(t, repo, ownerA, "Buy milk")
	mustDelete(t, repo, owner, task.ID())
	task.Complete(completedAt)

	err := repo.Save(context.Background(), task, anAttempt)

	if !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("Save error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	if _, err := repo.GetByID(context.Background(), domain.OwnedBy(owner), task.ID(), anAttempt); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Errorf("GetByID error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	if got := mustList(t, repo, owner); len(got) != 0 {
		t.Errorf("List() has %d tasks, want 0", len(got))
	}
}

func TestTaskRepository_ConcurrentUse_KeepsEveryTask(t *testing.T) {
	t.Parallel()
	const workers = 20
	repo := newRepo(t)
	ctx := context.Background()
	owner := mustOwnerID(t, ownerA)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	shared := mustAdd(t, repo, ownerA, "Contended")

	for i := range workers {
		created, discarded := newTask(t, ownerA, "Buy milk"), newTask(t, ownerA, "Discard me")
		wg.Go(func() {
			contended, err := repo.GetByID(ctx, domain.OwnedBy(owner), shared.ID(), anAttempt)
			if err != nil {
				errs <- err
				return
			}
			if i%2 == 0 {
				contended.Complete(completedAt)
			} else {
				contended.Reopen(completedAt)
			}
			if err := repo.Save(ctx, contended, anAttempt); err != nil {
				errs <- err
				return
			}
			for _, task := range []*domain.Task{created, discarded} {
				if err := repo.Add(ctx, task, anAttempt); err != nil {
					errs <- err
					return
				}
			}
			if err := repo.Delete(ctx, domain.OwnedBy(owner), discarded.ID(), anAttempt); err != nil {
				errs <- err
				return
			}
			created.Complete(completedAt)
			if err := repo.Save(ctx, created, anAttempt); err != nil {
				errs <- err
				return
			}
			if _, err := repo.List(ctx, domain.OwnedBy(owner), aListAttempt); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent call returned error %v", err)
	}
	tasks := mustList(t, repo, owner)
	if len(tasks) != workers+1 {
		t.Fatalf("List() has %d tasks, want %d", len(tasks), workers+1)
	}
	for _, task := range tasks {
		if task.ID() != shared.ID() && task.Status() != domain.Done {
			t.Errorf("task %v Status() = %v, want Done", task.ID(), task.Status())
		}
	}
}

func TestTaskRepository_Add_TimeWithNanoseconds_ReadsBackEqual(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	owner := mustOwnerID(t, ownerA)
	task, err := domain.NewTask(mustTitle(t, "Buy milk"), owner, createdAt.Add(123456789*time.Nanosecond))
	if err != nil {
		t.Fatalf("NewTask returned error %v", err)
	}
	task.Complete(completedAt.Add(987654321 * time.Nanosecond))
	if err := repo.Add(context.Background(), task, anAttempt); err != nil {
		t.Fatalf("Add returned error %v", err)
	}

	got := mustGet(t, repo, owner, task.ID())

	if !got.CreatedAt().Equal(task.CreatedAt()) || !got.UpdatedAt().Equal(task.UpdatedAt()) {
		t.Errorf("times = (%v, %v), want (%v, %v)", got.CreatedAt(), got.UpdatedAt(), task.CreatedAt(), task.UpdatedAt())
	}
}

func TestTaskRepository_EveryOwner_ReachesEveryTask(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	first := mustAdd(t, repo, ownerA, "Buy milk")
	second := mustAdd(t, repo, ownerB, "Walk dog")
	ctx, every := context.Background(), domain.EveryOwner{}

	all, listErr := repo.List(ctx, every, aListAttempt)
	got, getErr := repo.GetByID(ctx, every, second.ID(), anAttempt)
	deleteErr := repo.Delete(ctx, every, first.ID(), anAttempt)

	if err := errors.Join(listErr, getErr, deleteErr); err != nil {
		t.Fatalf("error = %v", err)
	}
	assertIDs(t, all, first, second)
	if got.ID() != second.ID() {
		t.Errorf("GetByID() = %v, want %v", got.ID(), second.ID())
	}
	assertIDs(t, mustList(t, repo, mustOwnerID(t, ownerB)), second)
}

func TestTaskRepository_NilScope_ReturnsErrOwnerIDRequired(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)

	_, err := repo.List(context.Background(), nil, aListAttempt)

	if !errors.Is(err, domain.ErrOwnerIDRequired) {
		t.Errorf("List(nil) error = %v, want %v", err, domain.ErrOwnerIDRequired)
	}
}

func TestTaskRepository_ZeroAttempt_ReturnsErrAttemptRequiredAndChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	owner := mustOwnerID(t, ownerA)

	calls := []struct {
		name string
		call func(*testing.T, *postgres.TaskRepository, *domain.Task) error
	}{
		{name: "Add", call: func(t *testing.T, repo *postgres.TaskRepository, _ *domain.Task) error {
			return repo.Add(ctx, newTask(t, ownerA, "Other"), domain.Attempt{})
		}},
		{name: "Save", call: func(_ *testing.T, repo *postgres.TaskRepository, existing *domain.Task) error {
			changed := *existing
			changed.Complete(completedAt)
			return repo.Save(ctx, &changed, domain.Attempt{})
		}},
		{name: "RecordAttempt", call: func(_ *testing.T, repo *postgres.TaskRepository, existing *domain.Task) error {
			return repo.RecordAttempt(ctx, existing, domain.Attempt{})
		}},
		{name: "Delete", call: func(_ *testing.T, repo *postgres.TaskRepository, existing *domain.Task) error {
			return repo.Delete(ctx, domain.OwnedBy(owner), existing.ID(), domain.Attempt{})
		}},
		{name: "GetByID", call: func(_ *testing.T, repo *postgres.TaskRepository, existing *domain.Task) error {
			_, err := repo.GetByID(ctx, domain.OwnedBy(owner), existing.ID(), domain.Attempt{})
			return err
		}},
		{name: "GetForChange", call: func(_ *testing.T, repo *postgres.TaskRepository, existing *domain.Task) error {
			_, err := repo.GetForChange(ctx, domain.OwnedBy(owner), existing.ID(), domain.Attempt{})
			return err
		}},
		{name: "RecordRefusal", call: func(_ *testing.T, repo *postgres.TaskRepository, _ *domain.Task) error {
			return repo.RecordRefusal(ctx, owner, domain.Attempt{})
		}},
		{name: "List", call: func(_ *testing.T, repo *postgres.TaskRepository, _ *domain.Task) error {
			_, err := repo.List(ctx, domain.OwnedBy(owner), domain.Attempt{})
			return err
		}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			existing := mustAdd(t, repo, ownerA, "Buy milk")

			err := tc.call(t, repo, existing)

			if !errors.Is(err, domain.ErrAttemptRequired) {
				t.Fatalf("error = %v, want %v", err, domain.ErrAttemptRequired)
			}
			assertIDs(t, mustList(t, repo, owner), existing)
			if got := mustGet(t, repo, owner, existing.ID()); got.Status() != domain.Open {
				t.Errorf("stored Status() = %v, want Open", got.Status())
			}
		})
	}
}

func TestTaskRepository_FailedChange_AuditsOnlyAMissingTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	calls := []struct {
		name string
		call func(*testing.T, *postgres.TaskRepository, *domain.Task) error
		want error
		// added is the outcomes of the entries the call writes.
		added []string
	}{
		{name: "duplicate Add", want: domain.ErrDuplicateTask,
			call: func(_ *testing.T, repo *postgres.TaskRepository, existing *domain.Task) error {
				return repo.Add(ctx, existing, anAttempt)
			}},
		{name: "Save of a missing task", want: domain.ErrTaskNotFound, added: []string{"not_found"},
			call: func(t *testing.T, repo *postgres.TaskRepository, _ *domain.Task) error {
				return repo.Save(ctx, newTask(t, ownerA, "Never added"), anAttempt)
			}},
		{name: "RecordAttempt on a task deleted since it was read", want: domain.ErrTaskNotFound, added: []string{"not_found"},
			call: func(t *testing.T, repo *postgres.TaskRepository, _ *domain.Task) error {
				return repo.RecordAttempt(ctx, newTask(t, ownerA, "Already gone"), anAttempt)
			}},
		{name: "Delete of a missing task", want: domain.ErrTaskNotFound, added: []string{"not_found"},
			call: func(_ *testing.T, repo *postgres.TaskRepository, _ *domain.Task) error {
				return repo.Delete(ctx, domain.EveryOwner{}, domain.NewTaskID(), anAttempt)
			}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)
			repo := postgres.NewTaskRepository(pool)
			existing := mustAdd(t, repo, ownerA, "Buy milk")

			err := tc.call(t, repo, existing)

			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if added := outcomes(t, pool)[1:]; !slices.Equal(added, tc.added) {
				t.Errorf("outcomes added = %v, want %v", added, tc.added)
			}
		})
	}
}

// outcomes returns the outcome of every audit entry, oldest first.
func outcomes(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), "SELECT outcome FROM "+postgres.Schema+".audit_entries ORDER BY id")
	if err != nil {
		t.Fatalf("reading audit entries: %v", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("reading audit entries: %v", err)
	}
	return got
}

func TestTaskRepository_NoTransaction_ReturnsAuditError(t *testing.T) {
	t.Parallel()
	pool := openPool(t)
	repo := postgres.NewTaskRepository(pool)
	task := newTask(t, ownerA, "Buy milk")
	pool.Close()

	err := repo.Add(context.Background(), task, anAttempt)

	var auditErr *domain.AuditError
	if !errors.As(err, &auditErr) || auditErr.TaskID != task.ID() || auditErr.Action != anAttempt.Action() {
		t.Errorf("Add() error = %v, want an *AuditError naming the attempt and task", err)
	}
}

func TestTaskRepository_ZeroTaskID_ReturnsErrTaskRequiredAndWritesNoAuditEntry(t *testing.T) {
	t.Parallel()
	ctx, every := context.Background(), domain.EveryOwner{}

	calls := []struct {
		name string
		call func(*postgres.TaskRepository) error
	}{
		{name: "GetByID", call: func(repo *postgres.TaskRepository) error {
			_, err := repo.GetByID(ctx, every, domain.TaskID{}, anAttempt)
			return err
		}},
		{name: "GetForChange", call: func(repo *postgres.TaskRepository) error {
			_, err := repo.GetForChange(ctx, every, domain.TaskID{}, anAttempt)
			return err
		}},
		{name: "Delete", call: func(repo *postgres.TaskRepository) error {
			return repo.Delete(ctx, every, domain.TaskID{}, anAttempt)
		}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)

			err := tc.call(postgres.NewTaskRepository(pool))

			if !errors.Is(err, domain.ErrTaskRequired) {
				t.Errorf("error = %v, want %v", err, domain.ErrTaskRequired)
			}
			if got := outcomes(t, pool); len(got) != 0 {
				t.Errorf("audit outcomes = %v, want none", got)
			}
		})
	}
}

func TestMigrations_AuditEntryMissingWhatItMustName_IsRejected(t *testing.T) {
	t.Parallel()
	const taskID = "TASK-7K2QXM9PZT"

	tests := []struct {
		name, action, taskID, ownerID, outcome string
	}{
		{"get without a task", "get", "", ownerA, "success"},
		{"successful create without a task", "create", "", ownerA, "success"},
		{"successful change without an owner", "delete", taskID, "", "success"},
		{"refusal without an owner", "list", "", "", "refused"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := openPool(t)

			_, err := pool.Exec(context.Background(),
				"INSERT INTO "+postgres.Schema+".audit_entries (actor_id, actor_email, action, task_id, task_owner_id, occurred_at, outcome) "+
					"VALUES ($1, 'ada@example.com', $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6)",
				ownerA, tt.action, tt.taskID, tt.ownerID, createdAt, tt.outcome)

			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
				t.Errorf("insert error = %v, want a check violation", err)
			}
		})
	}
}

const checkViolation = "23514"

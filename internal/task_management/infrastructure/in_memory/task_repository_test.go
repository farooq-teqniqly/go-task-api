package in_memory_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	"github.com/farooq-teqniqly/go-task-api/internal/task_management/infrastructure/in_memory"
)

var (
	createdAt   = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	completedAt = createdAt.Add(time.Hour)
	laterAt     = completedAt.Add(time.Hour)
)

const (
	ownerA = "USER-7K2QXM9PZT"
	ownerB = "USER-8M3RYN0QAV"
)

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

func mustAdd(t *testing.T, repo *in_memory.TaskRepository, owner, title string) *domain.Task {
	t.Helper()
	task := newTask(t, owner, title)
	if err := repo.Add(context.Background(), task); err != nil {
		t.Fatalf("Add(%q) returned error %v", title, err)
	}
	return task
}

func mustSave(t *testing.T, repo *in_memory.TaskRepository, task *domain.Task) {
	t.Helper()
	if err := repo.Save(context.Background(), task); err != nil {
		t.Fatalf("Save(%v) returned error %v", task.ID(), err)
	}
}

func mustGet(t *testing.T, repo *in_memory.TaskRepository, owner domain.OwnerID, id domain.TaskID) *domain.Task {
	t.Helper()
	task, err := repo.GetByID(context.Background(), owner, id)
	if err != nil {
		t.Fatalf("GetByID(%v) returned error %v", id, err)
	}
	return task
}

func mustDelete(t *testing.T, repo *in_memory.TaskRepository, owner domain.OwnerID, id domain.TaskID) {
	t.Helper()
	if err := repo.Delete(context.Background(), owner, id); err != nil {
		t.Fatalf("Delete(%v) returned error %v", id, err)
	}
}

func mustList(t *testing.T, repo *in_memory.TaskRepository, owner domain.OwnerID) []*domain.Task {
	t.Helper()
	tasks, err := repo.List(context.Background(), owner)
	if err != nil {
		t.Fatalf("List returned error %v", err)
	}
	return tasks
}

func ids(tasks []*domain.Task) []domain.TaskID {
	out := make([]domain.TaskID, len(tasks))
	for i, task := range tasks {
		out[i] = task.ID()
	}
	return out
}

func assertIDs(t *testing.T, got []*domain.Task, want ...*domain.Task) {
	t.Helper()
	gotIDs, wantIDs := ids(got), ids(want)
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("task ids = %v, want %v", gotIDs, wantIDs)
	}
}

func TestTaskRepository_Add_ValidTask_StoresIt(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	task := newTask(t, ownerA, "Buy milk")
	owner := mustOwnerID(t, ownerA)

	err := repo.Add(context.Background(), task)

	if err != nil {
		t.Fatalf("Add returned error %v", err)
	}
	stored := mustGet(t, repo, owner, task.ID())
	if stored.Title() != task.Title() || stored.OwnerID() != owner || stored.Status() != domain.Open {
		t.Errorf("stored task = (%v, %v, %v), want (%v, %v, Open)", stored.Title(), stored.OwnerID(), stored.Status(), task.Title(), owner)
	}
	if !stored.CreatedAt().Equal(createdAt) {
		t.Errorf("stored CreatedAt() = %v, want %v", stored.CreatedAt(), createdAt)
	}
}

func TestTaskRepository_Add_DuplicateID_ReturnsErrDuplicateTaskAndKeepsStoredTask(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	task := mustAdd(t, repo, ownerA, "Buy milk")
	changed := *task
	changed.Complete(completedAt)

	err := repo.Add(context.Background(), &changed)

	if !errors.Is(err, domain.ErrDuplicateTask) {
		t.Fatalf("Add error = %v, want %v", err, domain.ErrDuplicateTask)
	}
	owner := mustOwnerID(t, ownerA)
	if got := mustGet(t, repo, owner, task.ID()); got.Status() != domain.Open {
		t.Errorf("stored Status() = %v, want Open", got.Status())
	}
	assertIDs(t, mustList(t, repo, owner), task)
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
		call func(*in_memory.TaskRepository, *domain.Task) error
	}{
		{name: "Add", call: func(repo *in_memory.TaskRepository, task *domain.Task) error {
			return repo.Add(context.Background(), task)
		}},
		{name: "Save", call: func(repo *in_memory.TaskRepository, task *domain.Task) error {
			return repo.Save(context.Background(), task)
		}},
	}

	for _, c := range calls {
		for _, tc := range tasks {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				repo := in_memory.NewTaskRepository()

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

func TestTaskRepository_CancelledContext_ReturnsContextError(t *testing.T) {
	t.Parallel()
	owner := mustOwnerID(t, ownerA)

	tests := []struct {
		name string
		call func(context.Context, *in_memory.TaskRepository, *domain.Task) error
	}{
		{name: "Add", call: func(ctx context.Context, repo *in_memory.TaskRepository, _ *domain.Task) error {
			return repo.Add(ctx, newTask(t, ownerA, "Other"))
		}},
		{name: "Save", call: func(ctx context.Context, repo *in_memory.TaskRepository, existing *domain.Task) error {
			changed := *existing
			changed.Complete(completedAt)
			return repo.Save(ctx, &changed)
		}},
		{name: "Delete", call: func(ctx context.Context, repo *in_memory.TaskRepository, existing *domain.Task) error {
			return repo.Delete(ctx, owner, existing.ID())
		}},
		{name: "GetByID", call: func(ctx context.Context, repo *in_memory.TaskRepository, existing *domain.Task) error {
			_, err := repo.GetByID(ctx, owner, existing.ID())
			return err
		}},
		{name: "List", call: func(ctx context.Context, repo *in_memory.TaskRepository, _ *domain.Task) error {
			_, err := repo.List(ctx, owner)
			return err
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			existing := mustAdd(t, repo, ownerA, "Buy milk")
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			err := tc.call(ctx, repo, existing)

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want %v", err, context.Canceled)
			}
			assertIDs(t, mustList(t, repo, owner), existing)
			if got := mustGet(t, repo, owner, existing.ID()); got.Status() != domain.Open {
				t.Errorf("stored Status() = %v, want Open", got.Status())
			}
		})
	}
}

func TestTaskRepository_UnknownID_ReturnsErrTaskNotFound(t *testing.T) {
	t.Parallel()
	owner := mustOwnerID(t, ownerA)

	repos := []struct {
		name    string
		newRepo func(*testing.T) (*in_memory.TaskRepository, []*domain.Task)
	}{
		{name: "zero value", newRepo: func(*testing.T) (*in_memory.TaskRepository, []*domain.Task) {
			return &in_memory.TaskRepository{}, nil
		}},
		{name: "repository with a task", newRepo: func(t *testing.T) (*in_memory.TaskRepository, []*domain.Task) {
			repo := in_memory.NewTaskRepository()
			return repo, []*domain.Task{mustAdd(t, repo, ownerA, "Buy milk")}
		}},
	}

	calls := []struct {
		name string
		call func(*testing.T, *in_memory.TaskRepository) error
	}{
		{name: "Delete", call: func(_ *testing.T, repo *in_memory.TaskRepository) error {
			return repo.Delete(context.Background(), owner, domain.NewTaskID())
		}},
		{name: "GetByID", call: func(_ *testing.T, repo *in_memory.TaskRepository) error {
			_, err := repo.GetByID(context.Background(), owner, domain.NewTaskID())
			return err
		}},
		{name: "Save", call: func(t *testing.T, repo *in_memory.TaskRepository) error {
			return repo.Save(context.Background(), newTask(t, ownerA, "Never added"))
		}},
	}

	for _, r := range repos {
		for _, c := range calls {
			t.Run(r.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				repo, existing := r.newRepo(t)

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
		call func(*in_memory.TaskRepository, domain.TaskID) error
	}{
		{name: "Delete", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			return repo.Delete(context.Background(), other, id)
		}},
		{name: "GetByID", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			_, err := repo.GetByID(context.Background(), other, id)
			return err
		}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			task := mustAdd(t, repo, ownerA, "Buy milk")

			err := tc.call(repo, task.ID())

			if !errors.Is(err, domain.ErrTaskNotFound) {
				t.Fatalf("error = %v, want %v", err, domain.ErrTaskNotFound)
			}
			assertIDs(t, mustList(t, repo, mustOwnerID(t, ownerA)), task)
		})
	}
}

func TestTaskRepository_ZeroOwner_ReturnsErrOwnerIDRequired(t *testing.T) {
	t.Parallel()
	zero := domain.OwnerID{}

	calls := []struct {
		name string
		call func(*in_memory.TaskRepository, domain.TaskID) error
	}{
		{name: "Delete", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			return repo.Delete(context.Background(), zero, id)
		}},
		{name: "GetByID", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			_, err := repo.GetByID(context.Background(), zero, id)
			return err
		}},
		{name: "List", call: func(repo *in_memory.TaskRepository, _ domain.TaskID) error {
			_, err := repo.List(context.Background(), zero)
			return err
		}},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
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
		fetch func(*testing.T, *in_memory.TaskRepository) *domain.Task
	}{
		{name: "task passed to Add", fetch: func(t *testing.T, repo *in_memory.TaskRepository) *domain.Task {
			return mustAdd(t, repo, ownerA, "Buy milk")
		}},
		{name: "task passed to Save", fetch: func(t *testing.T, repo *in_memory.TaskRepository) *domain.Task {
			task := mustAdd(t, repo, ownerA, "Buy milk")
			mustSave(t, repo, task)
			return task
		}},
		{name: "task returned by GetByID", fetch: func(t *testing.T, repo *in_memory.TaskRepository) *domain.Task {
			task := mustAdd(t, repo, ownerA, "Buy milk")
			return mustGet(t, repo, owner, task.ID())
		}},
		{name: "task returned by List", fetch: func(t *testing.T, repo *in_memory.TaskRepository) *domain.Task {
			mustAdd(t, repo, ownerA, "Buy milk")
			return mustList(t, repo, owner)[0]
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			held := tc.fetch(t, repo)

			held.Complete(completedAt)

			stored := mustGet(t, repo, owner, held.ID())
			if stored.Status() != domain.Open {
				t.Errorf("stored Status() = %v, want Open", stored.Status())
			}
			if !stored.UpdatedAt().Equal(createdAt) {
				t.Errorf("stored UpdatedAt() = %v, want %v", stored.UpdatedAt(), createdAt)
			}
		})
	}
}

func TestTaskRepository_Delete_ExistingTask_RemovesOnlyThatTask(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	owner := mustOwnerID(t, ownerA)
	first := mustAdd(t, repo, ownerA, "First")
	second := mustAdd(t, repo, ownerA, "Second")
	third := mustAdd(t, repo, ownerA, "Third")

	err := repo.Delete(context.Background(), owner, second.ID())

	if err != nil {
		t.Fatalf("Delete returned error %v", err)
	}
	if _, err := repo.GetByID(context.Background(), owner, second.ID()); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Errorf("GetByID(deleted) error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	assertIDs(t, mustList(t, repo, owner), first, third)
	if got := mustGet(t, repo, owner, third.ID()); got.Title() != third.Title() {
		t.Errorf("GetByID(third) Title() = %v, want %v", got.Title(), third.Title())
	}
}

func TestTaskRepository_GetByID_EarlierTaskDeletedAfterwards_ReturnedTaskKeepsItsValues(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	owner := mustOwnerID(t, ownerA)
	first := mustAdd(t, repo, ownerA, "First")
	second := mustAdd(t, repo, ownerA, "Second")
	mustAdd(t, repo, ownerA, "Third")
	got := mustGet(t, repo, owner, second.ID())

	mustDelete(t, repo, owner, first.ID())

	if got.ID() != second.ID() {
		t.Errorf("ID() = %v, want %v", got.ID(), second.ID())
	}
	if got.Title() != second.Title() {
		t.Errorf("Title() = %v, want %v", got.Title(), second.Title())
	}
}

func TestTaskRepository_GetByID_TaskAddedAfterDelete_ReturnsThatTask(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	owner := mustOwnerID(t, ownerA)
	first := mustAdd(t, repo, ownerA, "First")
	mustAdd(t, repo, ownerA, "Second")
	mustDelete(t, repo, owner, first.ID())
	third := mustAdd(t, repo, ownerA, "Third")

	got, err := repo.GetByID(context.Background(), owner, third.ID())

	if err != nil {
		t.Fatalf("GetByID returned error %v", err)
	}
	if got.ID() != third.ID() {
		t.Errorf("ID() = %v, want %v", got.ID(), third.ID())
	}
}

func TestTaskRepository_List_NoTasksForOwner_ReturnsEmptySlice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		repo func(*testing.T) *in_memory.TaskRepository
	}{
		{name: "constructed", repo: func(*testing.T) *in_memory.TaskRepository { return in_memory.NewTaskRepository() }},
		{name: "zero value", repo: func(*testing.T) *in_memory.TaskRepository { return &in_memory.TaskRepository{} }},
		{name: "only another owner has tasks", repo: func(t *testing.T) *in_memory.TaskRepository {
			repo := in_memory.NewTaskRepository()
			mustAdd(t, repo, ownerB, "Not yours")
			return repo
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.repo(t).List(context.Background(), mustOwnerID(t, ownerA))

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
	repo := in_memory.NewTaskRepository()
	first := mustAdd(t, repo, ownerA, "First")
	otherFirst := mustAdd(t, repo, ownerB, "Other first")
	second := mustAdd(t, repo, ownerA, "Second")
	otherSecond := mustAdd(t, repo, ownerB, "Other second")
	third := mustAdd(t, repo, ownerA, "Third")

	gotA, errA := repo.List(context.Background(), mustOwnerID(t, ownerA))
	gotB, errB := repo.List(context.Background(), mustOwnerID(t, ownerB))

	if errA != nil || errB != nil {
		t.Fatalf("List returned errors %v, %v", errA, errB)
	}
	assertIDs(t, gotA, first, second, third)
	assertIDs(t, gotB, otherFirst, otherSecond)
}

func TestTaskRepository_Save_ChangedStatus_StoresIt(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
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
		tc.change(task)

		err := repo.Save(context.Background(), task)

		if err != nil {
			t.Fatalf("%s: Save returned error %v", tc.name, err)
		}
		stored := mustGet(t, repo, owner, task.ID())
		if stored.Status() != tc.wantStatus || !stored.UpdatedAt().Equal(tc.wantUpdatedAt) {
			t.Errorf("%s: stored task = (%v, %v), want (%v, %v)", tc.name, stored.Status(), stored.UpdatedAt(), tc.wantStatus, tc.wantUpdatedAt)
		}
	}
}

func TestTaskRepository_Save_StaleCopy_LastWriteWins(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	owner := mustOwnerID(t, ownerA)
	task := mustAdd(t, repo, ownerA, "Buy milk")
	first, second := mustGet(t, repo, owner, task.ID()), mustGet(t, repo, owner, task.ID())
	first.Complete(completedAt)
	mustSave(t, repo, first)

	err := repo.Save(context.Background(), second)

	if err != nil {
		t.Fatalf("Save returned error %v", err)
	}
	if got := mustGet(t, repo, owner, task.ID()); got.Status() != domain.Open {
		t.Errorf("stored Status() = %v, want Open", got.Status())
	}
}

func TestTaskRepository_Save_ExistingTask_KeepsInsertionOrder(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	first := mustAdd(t, repo, ownerA, "First")
	second := mustAdd(t, repo, ownerA, "Second")
	first.Complete(completedAt)

	mustSave(t, repo, first)

	assertIDs(t, mustList(t, repo, mustOwnerID(t, ownerA)), first, second)
}

func TestTaskRepository_Save_DeletedTask_ReturnsErrTaskNotFoundAndDoesNotResurrectIt(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	owner := mustOwnerID(t, ownerA)
	task := mustAdd(t, repo, ownerA, "Buy milk")
	mustDelete(t, repo, owner, task.ID())
	task.Complete(completedAt)

	err := repo.Save(context.Background(), task)

	if !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("Save error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	if _, err := repo.GetByID(context.Background(), owner, task.ID()); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Errorf("GetByID error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	if got := mustList(t, repo, owner); len(got) != 0 {
		t.Errorf("List() has %d tasks, want 0", len(got))
	}
}

func TestTaskRepository_ZeroValue_BehavesAsEmptyRepository(t *testing.T) {
	t.Parallel()
	repo := &in_memory.TaskRepository{}
	task := newTask(t, ownerA, "Buy milk")
	owner := mustOwnerID(t, ownerA)

	err := repo.Add(context.Background(), task)

	if err != nil {
		t.Fatalf("Add returned error %v", err)
	}
	if got := mustGet(t, repo, owner, task.ID()); got.ID() != task.ID() {
		t.Errorf("GetByID ID() = %v, want %v", got.ID(), task.ID())
	}
	assertIDs(t, mustList(t, repo, owner), task)
}

func TestTaskRepository_ConcurrentUse_KeepsEveryTask(t *testing.T) {
	t.Parallel()
	const workers = 50
	repo := in_memory.NewTaskRepository()
	ctx := context.Background()
	owner := mustOwnerID(t, ownerA)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	shared := mustAdd(t, repo, ownerA, "Contended")

	for i := range workers {
		created, discarded := newTask(t, ownerA, "Buy milk"), newTask(t, ownerA, "Discard me")
		wg.Go(func() {
			contended, err := repo.GetByID(ctx, owner, shared.ID())
			if err != nil {
				errs <- err
				return
			}
			if i%2 == 0 {
				contended.Complete(completedAt)
			} else {
				contended.Reopen(completedAt)
			}
			if err := repo.Save(ctx, contended); err != nil {
				errs <- err
				return
			}
			for _, task := range []*domain.Task{created, discarded} {
				if err := repo.Add(ctx, task); err != nil {
					errs <- err
					return
				}
			}
			if err := repo.Delete(ctx, owner, discarded.ID()); err != nil {
				errs <- err
				return
			}
			created.Complete(completedAt)
			if err := repo.Save(ctx, created); err != nil {
				errs <- err
				return
			}
			if _, err := repo.GetByID(ctx, owner, created.ID()); err != nil {
				errs <- err
				return
			}
			if _, err := repo.List(ctx, owner); err != nil {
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
		if task.ID() == shared.ID() {
			continue
		}
		if task.Status() != domain.Done {
			t.Errorf("task %v Status() = %v, want Done", task.ID(), task.Status())
		}
	}
}

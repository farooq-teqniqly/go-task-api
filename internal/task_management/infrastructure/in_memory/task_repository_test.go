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

func mustTitle(t *testing.T, s string) domain.Title {
	t.Helper()
	title, err := domain.NewTitle(s)
	if err != nil {
		t.Fatalf("NewTitle(%q) returned error %v", s, err)
	}
	return title
}

func mustOwnerID(t *testing.T) domain.OwnerID {
	t.Helper()
	id, err := domain.ParseOwnerID("USER-7K2QXM9PZT")
	if err != nil {
		t.Fatalf("ParseOwnerID returned error %v", err)
	}
	return id
}

func mustCreate(t *testing.T, repo *in_memory.TaskRepository, title string) *domain.Task {
	t.Helper()
	task, err := repo.Create(context.Background(), mustTitle(t, title), mustOwnerID(t), createdAt)
	if err != nil {
		t.Fatalf("Create(%q) returned error %v", title, err)
	}
	return task
}

func mustGet(t *testing.T, repo *in_memory.TaskRepository, id domain.TaskID) *domain.Task {
	t.Helper()
	task, err := repo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID(%v) returned error %v", id, err)
	}
	return task
}

func mustDelete(t *testing.T, repo *in_memory.TaskRepository, id domain.TaskID) {
	t.Helper()
	if err := repo.Delete(context.Background(), id); err != nil {
		t.Fatalf("Delete(%v) returned error %v", id, err)
	}
}

func mustUpdate(t *testing.T, repo *in_memory.TaskRepository, id domain.TaskID, status domain.Status, now time.Time) *domain.Task {
	t.Helper()
	task, err := repo.Update(context.Background(), id, status, now)
	if err != nil {
		t.Fatalf("Update(%v, %v) returned error %v", id, status, err)
	}
	return task
}

func mustList(t *testing.T, repo *in_memory.TaskRepository) []*domain.Task {
	t.Helper()
	tasks, err := repo.List(context.Background())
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

func TestTaskRepository_Create_ValidInput_StoresOpenTask(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	title := mustTitle(t, "Buy milk")
	owner := mustOwnerID(t)

	created, err := repo.Create(context.Background(), title, owner, createdAt)

	if err != nil {
		t.Fatalf("Create returned error %v", err)
	}
	stored := mustGet(t, repo, created.ID())
	if stored.Title() != title || stored.OwnerID() != owner || stored.Status() != domain.Open {
		t.Errorf("stored task = (%v, %v, %v), want (%v, %v, Open)", stored.Title(), stored.OwnerID(), stored.Status(), title, owner)
	}
	if !stored.CreatedAt().Equal(createdAt) {
		t.Errorf("stored CreatedAt() = %v, want %v", stored.CreatedAt(), createdAt)
	}
}

func TestTaskRepository_Create_InvalidInput_ReturnsErrorAndStoresNothing(t *testing.T) {
	t.Parallel()

	title, owner := mustTitle(t, "Buy milk"), mustOwnerID(t)

	tests := []struct {
		name    string
		title   domain.Title
		owner   domain.OwnerID
		now     time.Time
		wantErr error
	}{
		{name: "zero title", title: domain.Title{}, owner: owner, now: createdAt, wantErr: domain.ErrTitleRequired},
		{name: "zero owner", title: title, owner: domain.OwnerID{}, now: createdAt, wantErr: domain.ErrOwnerIDRequired},
		{name: "zero time", title: title, owner: owner, now: time.Time{}, wantErr: domain.ErrCreatedAtRequired},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()

			task, err := repo.Create(context.Background(), tc.title, tc.owner, tc.now)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Create error = %v, want %v", err, tc.wantErr)
			}
			if task != nil {
				t.Errorf("Create returned a task alongside error %v", err)
			}
			if got := mustList(t, repo); len(got) != 0 {
				t.Errorf("List() has %d tasks, want 0", len(got))
			}
		})
	}
}

func TestTaskRepository_CancelledContext_ReturnsContextError(t *testing.T) {
	t.Parallel()
	title, owner := mustTitle(t, "Other"), mustOwnerID(t)

	tests := []struct {
		name string
		call func(context.Context, *in_memory.TaskRepository, domain.TaskID) error
	}{
		{name: "Create", call: func(ctx context.Context, repo *in_memory.TaskRepository, _ domain.TaskID) error {
			_, err := repo.Create(ctx, title, owner, createdAt)
			return err
		}},
		{name: "Delete", call: func(ctx context.Context, repo *in_memory.TaskRepository, id domain.TaskID) error {
			return repo.Delete(ctx, id)
		}},
		{name: "GetByID", call: func(ctx context.Context, repo *in_memory.TaskRepository, id domain.TaskID) error {
			_, err := repo.GetByID(ctx, id)
			return err
		}},
		{name: "List", call: func(ctx context.Context, repo *in_memory.TaskRepository, _ domain.TaskID) error {
			_, err := repo.List(ctx)
			return err
		}},
		{name: "Update", call: func(ctx context.Context, repo *in_memory.TaskRepository, id domain.TaskID) error {
			_, err := repo.Update(ctx, id, domain.Done, completedAt)
			return err
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			existing := mustCreate(t, repo, "Buy milk")
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			err := tc.call(ctx, repo, existing.ID())

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want %v", err, context.Canceled)
			}
			assertIDs(t, mustList(t, repo), existing)
			if got := mustGet(t, repo, existing.ID()); got.Status() != domain.Open {
				t.Errorf("stored Status() = %v, want Open", got.Status())
			}
		})
	}
}

func TestTaskRepository_UnknownID_ReturnsErrTaskNotFound(t *testing.T) {
	t.Parallel()

	repos := []struct {
		name    string
		newRepo func(*testing.T) (*in_memory.TaskRepository, []*domain.Task)
	}{
		{name: "zero value", newRepo: func(*testing.T) (*in_memory.TaskRepository, []*domain.Task) {
			return &in_memory.TaskRepository{}, nil
		}},
		{name: "repository with a task", newRepo: func(t *testing.T) (*in_memory.TaskRepository, []*domain.Task) {
			repo := in_memory.NewTaskRepository()
			return repo, []*domain.Task{mustCreate(t, repo, "Buy milk")}
		}},
	}

	calls := []struct {
		name string
		call func(*in_memory.TaskRepository, domain.TaskID) error
	}{
		{name: "Delete", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			return repo.Delete(context.Background(), id)
		}},
		{name: "GetByID", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			_, err := repo.GetByID(context.Background(), id)
			return err
		}},
		{name: "Update", call: func(repo *in_memory.TaskRepository, id domain.TaskID) error {
			_, err := repo.Update(context.Background(), id, domain.Done, completedAt)
			return err
		}},
	}

	for _, r := range repos {
		for _, c := range calls {
			t.Run(r.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				repo, existing := r.newRepo(t)

				err := c.call(repo, domain.NewTaskID())

				if !errors.Is(err, domain.ErrTaskNotFound) {
					t.Fatalf("error = %v, want %v", err, domain.ErrTaskNotFound)
				}
				assertIDs(t, mustList(t, repo), existing...)
			})
		}
	}
}

func TestTaskRepository_ReturnedTaskChanged_StoredTaskUnchanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fetch func(*testing.T, *in_memory.TaskRepository, *domain.Task) *domain.Task
	}{
		{
			name: "task returned by Create",
			fetch: func(_ *testing.T, _ *in_memory.TaskRepository, created *domain.Task) *domain.Task {
				return created
			},
		},
		{
			name: "task returned by GetByID",
			fetch: func(t *testing.T, repo *in_memory.TaskRepository, created *domain.Task) *domain.Task {
				return mustGet(t, repo, created.ID())
			},
		},
		{
			name: "task returned by List",
			fetch: func(t *testing.T, repo *in_memory.TaskRepository, _ *domain.Task) *domain.Task {
				return mustList(t, repo)[0]
			},
		},
		{
			name: "task returned by Update",
			fetch: func(t *testing.T, repo *in_memory.TaskRepository, created *domain.Task) *domain.Task {
				return mustUpdate(t, repo, created.ID(), domain.Open, completedAt)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			created := mustCreate(t, repo, "Buy milk")
			returned := tc.fetch(t, repo, created)

			returned.Complete(completedAt)

			stored := mustGet(t, repo, created.ID())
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
	first := mustCreate(t, repo, "First")
	second := mustCreate(t, repo, "Second")
	third := mustCreate(t, repo, "Third")

	err := repo.Delete(context.Background(), second.ID())

	if err != nil {
		t.Fatalf("Delete returned error %v", err)
	}
	if _, err := repo.GetByID(context.Background(), second.ID()); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Errorf("GetByID(deleted) error = %v, want %v", err, domain.ErrTaskNotFound)
	}
	assertIDs(t, mustList(t, repo), first, third)
	if got := mustGet(t, repo, third.ID()); got.Title() != third.Title() {
		t.Errorf("GetByID(third) Title() = %v, want %v", got.Title(), third.Title())
	}
}

func TestTaskRepository_GetByID_EarlierTaskDeletedAfterwards_ReturnedTaskKeepsItsValues(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	first := mustCreate(t, repo, "First")
	second := mustCreate(t, repo, "Second")
	mustCreate(t, repo, "Third")
	got := mustGet(t, repo, second.ID())

	mustDelete(t, repo, first.ID())

	if got.ID() != second.ID() {
		t.Errorf("ID() = %v, want %v", got.ID(), second.ID())
	}
	if got.Title() != second.Title() {
		t.Errorf("Title() = %v, want %v", got.Title(), second.Title())
	}
}

func TestTaskRepository_GetByID_TaskCreatedAfterDelete_ReturnsThatTask(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	first := mustCreate(t, repo, "First")
	mustCreate(t, repo, "Second")
	mustDelete(t, repo, first.ID())
	third := mustCreate(t, repo, "Third")

	got, err := repo.GetByID(context.Background(), third.ID())

	if err != nil {
		t.Fatalf("GetByID returned error %v", err)
	}
	if got.ID() != third.ID() {
		t.Errorf("ID() = %v, want %v", got.ID(), third.ID())
	}
}

func TestTaskRepository_List_EmptyRepository_ReturnsEmptySlice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		repo *in_memory.TaskRepository
	}{
		{name: "constructed", repo: in_memory.NewTaskRepository()},
		{name: "zero value", repo: &in_memory.TaskRepository{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.repo.List(context.Background())

			if err != nil {
				t.Fatalf("List returned error %v", err)
			}
			if got == nil || len(got) != 0 {
				t.Fatalf("List() = %#v, want an empty non-nil slice", got)
			}
		})
	}
}

func TestTaskRepository_List_SeveralTasks_ReturnsThemInCreationOrder(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	first := mustCreate(t, repo, "First")
	second := mustCreate(t, repo, "Second")
	third := mustCreate(t, repo, "Third")

	got, err := repo.List(context.Background())

	if err != nil {
		t.Fatalf("List returned error %v", err)
	}
	assertIDs(t, got, first, second, third)
}

func TestTaskRepository_Update_KnownStatus_StoresTransition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		startDone     bool
		status        domain.Status
		at            time.Time
		wantUpdatedAt time.Time
	}{
		{name: "open task to done", startDone: false, status: domain.Done, at: laterAt, wantUpdatedAt: laterAt},
		{name: "done task to open", startDone: true, status: domain.Open, at: laterAt, wantUpdatedAt: laterAt},
		{name: "open task to done at its last update time", startDone: false, status: domain.Done, at: createdAt, wantUpdatedAt: createdAt},
		{name: "open task to open is unchanged", startDone: false, status: domain.Open, at: laterAt, wantUpdatedAt: createdAt},
		{name: "done task to done is unchanged", startDone: true, status: domain.Done, at: laterAt, wantUpdatedAt: completedAt},
		{name: "done task to done with an earlier time is unchanged", startDone: true, status: domain.Done, at: createdAt, wantUpdatedAt: completedAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			created := mustCreate(t, repo, "Buy milk")
			if tc.startDone {
				mustUpdate(t, repo, created.ID(), domain.Done, completedAt)
			}

			returned, err := repo.Update(context.Background(), created.ID(), tc.status, tc.at)

			if err != nil {
				t.Fatalf("Update returned error %v", err)
			}
			for source, task := range map[string]*domain.Task{"returned": returned, "stored": mustGet(t, repo, created.ID())} {
				if task.Status() != tc.status {
					t.Errorf("%s Status() = %v, want %v", source, task.Status(), tc.status)
				}
				if !task.UpdatedAt().Equal(tc.wantUpdatedAt) {
					t.Errorf("%s UpdatedAt() = %v, want %v", source, task.UpdatedAt(), tc.wantUpdatedAt)
				}
			}
		})
	}
}

func TestTaskRepository_Update_UnknownStatus_ReturnsErrUnknownStatus(t *testing.T) {
	t.Parallel()
	repo := in_memory.NewTaskRepository()
	created := mustCreate(t, repo, "Buy milk")

	task, err := repo.Update(context.Background(), created.ID(), domain.Status(99), completedAt)

	if !errors.Is(err, domain.ErrUnknownStatus) {
		t.Fatalf("Update error = %v, want %v", err, domain.ErrUnknownStatus)
	}
	if task != nil {
		t.Errorf("Update returned a task alongside error %v", err)
	}
	stored := mustGet(t, repo, created.ID())
	if stored.Status() != domain.Open || !stored.UpdatedAt().Equal(createdAt) {
		t.Errorf("stored task = (%v, %v), want (Open, %v)", stored.Status(), stored.UpdatedAt(), createdAt)
	}
}

func TestTaskRepository_Update_TimeBeforeLastChange_ReturnsErrorAndChangesNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		startDone     bool
		status        domain.Status
		at            time.Time
		wantUpdatedAt time.Time
	}{
		{name: "zero time", startDone: false, status: domain.Done, at: time.Time{}, wantUpdatedAt: createdAt},
		{name: "before creation", startDone: false, status: domain.Done, at: createdAt.Add(-time.Minute), wantUpdatedAt: createdAt},
		{name: "before completion", startDone: true, status: domain.Open, at: createdAt, wantUpdatedAt: completedAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := in_memory.NewTaskRepository()
			created := mustCreate(t, repo, "Buy milk")
			wantStatus := domain.Open
			if tc.startDone {
				mustUpdate(t, repo, created.ID(), domain.Done, completedAt)
				wantStatus = domain.Done
			}

			task, err := repo.Update(context.Background(), created.ID(), tc.status, tc.at)

			if !errors.Is(err, domain.ErrTimeBeforeLastUpdate) {
				t.Fatalf("Update error = %v, want %v", err, domain.ErrTimeBeforeLastUpdate)
			}
			if task != nil {
				t.Errorf("Update returned a task alongside error %v", err)
			}
			stored := mustGet(t, repo, created.ID())
			if stored.Status() != wantStatus || !stored.UpdatedAt().Equal(tc.wantUpdatedAt) {
				t.Errorf("stored task = (%v, %v), want (%v, %v)", stored.Status(), stored.UpdatedAt(), wantStatus, tc.wantUpdatedAt)
			}
		})
	}
}

func TestTaskRepository_ZeroValue_BehavesAsEmptyRepository(t *testing.T) {
	t.Parallel()
	repo := &in_memory.TaskRepository{}

	created, err := repo.Create(context.Background(), mustTitle(t, "Buy milk"), mustOwnerID(t), createdAt)

	if err != nil {
		t.Fatalf("Create returned error %v", err)
	}
	if got := mustGet(t, repo, created.ID()); got.ID() != created.ID() {
		t.Errorf("GetByID ID() = %v, want %v", got.ID(), created.ID())
	}
	assertIDs(t, mustList(t, repo), created)
}

func TestTaskRepository_ConcurrentUse_KeepsEveryTask(t *testing.T) {
	t.Parallel()
	const workers = 50
	repo := in_memory.NewTaskRepository()
	ctx := context.Background()
	title, owner := mustTitle(t, "Buy milk"), mustOwnerID(t)
	errs := make(chan error, workers)
	var wg sync.WaitGroup

	for range workers {
		wg.Go(func() {
			created, err := repo.Create(ctx, title, owner, createdAt)
			if err != nil {
				errs <- err
				return
			}
			discarded, err := repo.Create(ctx, title, owner, createdAt)
			if err != nil {
				errs <- err
				return
			}
			if err := repo.Delete(ctx, discarded.ID()); err != nil {
				errs <- err
				return
			}
			if _, err := repo.Update(ctx, created.ID(), domain.Done, completedAt); err != nil {
				errs <- err
				return
			}
			if _, err := repo.GetByID(ctx, created.ID()); err != nil {
				errs <- err
				return
			}
			if _, err := repo.List(ctx); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent call returned error %v", err)
	}
	tasks := mustList(t, repo)
	if len(tasks) != workers {
		t.Fatalf("List() has %d tasks, want %d", len(tasks), workers)
	}
	for _, task := range tasks {
		if task.Status() != domain.Done {
			t.Errorf("task %v Status() = %v, want Done", task.ID(), task.Status())
		}
	}
}

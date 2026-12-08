// Package in_memory holds the task-management context's in-memory repository.
package in_memory

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

var _ domain.TaskRepository = (*TaskRepository)(nil)

// TaskRepository is a domain.TaskRepository that keeps tasks in memory. It is safe for
// concurrent use. Tasks it returns are copies, so changing one does not change the stored
// task. The zero value is an empty repository ready to use.
type TaskRepository struct {
	mu    sync.RWMutex
	tasks []domain.Task
	byID  map[domain.TaskID]int
}

// NewTaskRepository returns an empty repository.
func NewTaskRepository() *TaskRepository {
	return &TaskRepository{}
}

// Create stores a new open task created at now and returns a copy of it. It returns the
// error from domain.NewTask if the arguments are invalid.
func (r *TaskRepository) Create(ctx context.Context, title domain.Title, ownerID domain.OwnerID, now time.Time) (*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	task, err := domain.NewTask(title, ownerID, now)
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.byID == nil {
		r.byID = make(map[domain.TaskID]int)
	}
	r.byID[task.ID()] = len(r.tasks)
	r.tasks = append(r.tasks, *task)
	return task, nil
}

// Delete removes the task with the given id. It returns domain.ErrTaskNotFound if there is
// none.
func (r *TaskRepository) Delete(ctx context.Context, id domain.TaskID) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	index, ok := r.byID[id]

	if !ok {
		return domain.ErrTaskNotFound
	}

	r.tasks = slices.Delete(r.tasks, index, index+1)
	delete(r.byID, id)

	for i := index; i < len(r.tasks); i++ {
		r.byID[r.tasks[i].ID()] = i
	}

	return nil
}

// GetByID returns a copy of the task with the given id, or domain.ErrTaskNotFound if
// there is none.
func (r *TaskRepository) GetByID(ctx context.Context, id domain.TaskID) (*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	index, ok := r.byID[id]

	if !ok {
		return nil, domain.ErrTaskNotFound
	}

	// Return a copy: a pointer into r.tasks would let callers mutate stored state outside
	// the lock, and would go stale when Delete shifts the slice.
	task := r.tasks[index]
	return &task, nil
}

// List returns copies of every task in creation order, or an empty slice if there are
// none.
func (r *TaskRepository) List(ctx context.Context) ([]*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	tasks := make([]*domain.Task, len(r.tasks))
	for i := range r.tasks {
		task := r.tasks[i]
		tasks[i] = &task
	}
	return tasks, nil
}

// Update moves the task with the given id to status at now and returns a copy of it.
// Moving a task to the status it already has changes nothing, whatever now is. It returns
// domain.ErrUnknownStatus if status is neither Open nor Done, domain.ErrTaskNotFound if
// there is no such task, and domain.ErrTimeBeforeLastUpdate if a change is dated before
// the task's last update.
func (r *TaskRepository) Update(ctx context.Context, id domain.TaskID, status domain.Status, now time.Time) (*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var transition func(*domain.Task, time.Time)
	switch status {
	case domain.Open:
		transition = (*domain.Task).Reopen
	case domain.Done:
		transition = (*domain.Task).Complete
	default:
		return nil, domain.ErrUnknownStatus
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	index, ok := r.byID[id]
	if !ok {
		return nil, domain.ErrTaskNotFound
	}

	stored := &r.tasks[index]
	if stored.Status() != status && now.Before(stored.UpdatedAt()) {
		return nil, domain.ErrTimeBeforeLastUpdate
	}
	transition(stored, now)

	task := *stored
	return &task, nil
}

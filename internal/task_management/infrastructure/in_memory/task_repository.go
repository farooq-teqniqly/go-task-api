// Package in_memory holds the task-management context's in-memory repository.
package in_memory

import (
	"context"
	"slices"
	"sync"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

var _ domain.TaskRepository = (*TaskRepository)(nil)

// TaskRepository is a domain.TaskRepository that keeps tasks in memory. It is safe for
// concurrent use. Tasks it takes and returns are copies, so changing one does not change
// the stored task until it is passed to Save. The zero value is an empty repository ready
// to use.
type TaskRepository struct {
	mu    sync.RWMutex
	tasks []domain.Task
	byID  map[domain.TaskID]int
}

// NewTaskRepository returns an empty repository.
func NewTaskRepository() *TaskRepository {
	return &TaskRepository{}
}

// Add stores a copy of task. It returns domain.ErrTaskRequired if task is nil or has no
// id, and domain.ErrDuplicateTask if a task with that id is already stored.
func (r *TaskRepository) Add(ctx context.Context, task *domain.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if task == nil || task.ID().IsZero() {
		return domain.ErrTaskRequired
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.byID[task.ID()]; ok {
		return domain.ErrDuplicateTask
	}
	if r.byID == nil {
		r.byID = make(map[domain.TaskID]int)
	}
	r.byID[task.ID()] = len(r.tasks)
	r.tasks = append(r.tasks, *task)
	return nil
}

// Save replaces the stored task that has the same id and owner with a copy of task, last
// write wins. It returns domain.ErrTaskRequired if task is nil or has no id, and
// domain.ErrTaskNotFound if there is no such stored task, so a deleted task is never
// recreated.
func (r *TaskRepository) Save(ctx context.Context, task *domain.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if task == nil || task.ID().IsZero() {
		return domain.ErrTaskRequired
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	index, ok := r.find(task.OwnerID(), task.ID())
	if !ok {
		return domain.ErrTaskNotFound
	}
	r.tasks[index] = *task
	return nil
}

// Delete removes the owner's task with the given id. It returns domain.ErrTaskNotFound if
// there is none.
func (r *TaskRepository) Delete(ctx context.Context, owner domain.OwnerID, id domain.TaskID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if owner.IsZero() {
		return domain.ErrOwnerIDRequired
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	index, ok := r.find(owner, id)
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

// GetByID returns a copy of the owner's task with the given id, or domain.ErrTaskNotFound
// if there is none.
func (r *TaskRepository) GetByID(ctx context.Context, owner domain.OwnerID, id domain.TaskID) (*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if owner.IsZero() {
		return nil, domain.ErrOwnerIDRequired
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	index, ok := r.find(owner, id)
	if !ok {
		return nil, domain.ErrTaskNotFound
	}

	// Return a copy: a pointer into r.tasks would let callers mutate stored state outside
	// the lock, and would go stale when Delete shifts the slice.
	task := r.tasks[index]
	return &task, nil
}

// List returns copies of the owner's tasks in the order they were added, or an empty slice
// if there are none.
func (r *TaskRepository) List(ctx context.Context, owner domain.OwnerID) ([]*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if owner.IsZero() {
		return nil, domain.ErrOwnerIDRequired
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	tasks := make([]*domain.Task, 0, len(r.tasks))
	for i := range r.tasks {
		if r.tasks[i].OwnerID() != owner {
			continue
		}
		task := r.tasks[i]
		tasks = append(tasks, &task)
	}
	return tasks, nil
}

// find returns the index of the owner's task with the given id. The caller must hold r.mu.
func (r *TaskRepository) find(owner domain.OwnerID, id domain.TaskID) (int, bool) {
	index, ok := r.byID[id]
	if !ok || r.tasks[index].OwnerID() != owner {
		return 0, false
	}
	return index, true
}

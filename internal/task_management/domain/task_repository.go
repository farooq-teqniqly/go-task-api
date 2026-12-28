package domain

import (
	"context"
	"errors"
)

var (
	// ErrTaskNotFound is returned when no task in scope has the requested id.
	ErrTaskNotFound = errors.New("task not found")
	// ErrDuplicateTask is returned by Add when a task with the same id is already stored.
	ErrDuplicateTask = errors.New("task already exists")
	// ErrTaskRequired is returned by Add and Save when the task is nil or has no identity,
	// as a zero-value Task does.
	ErrTaskRequired = errors.New("task is required")
)

// TaskRepository stores tasks. Tasks it takes and returns are copies: a caller changes a
// task through Task behaviors such as Complete and Reopen, then persists the change with
// Save. Changing a task without saving it does not change the stored task.
//
// Save is last-write-wins: the repository keeps no version, so a Save made from a stale
// copy overwrites a newer one. Optimistic concurrency is deliberately not implemented;
// see https://github.com/farooq-teqniqly/go-task-api/issues/8 for the conditions that
// call for adding it.
//
// Every method returns the context's error, without touching storage, if ctx is done.
// Reads and deletes take a Scope: a task outside it is reported as ErrTaskNotFound, the
// same as a missing one, and a nil Scope or a SingleOwner without an owner is rejected with
// ErrOwnerIDRequired.
type TaskRepository interface {
	// Add stores a new task. It returns ErrTaskRequired if task is nil or has no id, and
	// ErrDuplicateTask if a task with that id is already stored.
	Add(ctx context.Context, task *Task) error
	// Save replaces the stored task that has the same id and owner, last write wins. It
	// returns ErrTaskRequired if task is nil or has no id, and ErrTaskNotFound if there is
	// no such stored task, so it never recreates a deleted task.
	Save(ctx context.Context, task *Task) error
	// GetByID returns the task in scope with the given id, or ErrTaskNotFound if there is
	// none.
	GetByID(ctx context.Context, scope Scope, id TaskID) (*Task, error)
	// List returns the tasks in scope in the order they were added, or an empty slice if
	// there are none.
	List(ctx context.Context, scope Scope) ([]*Task, error)
	// Delete removes the task in scope with the given id. It returns ErrTaskNotFound if
	// there is none.
	Delete(ctx context.Context, scope Scope, id TaskID) error
}

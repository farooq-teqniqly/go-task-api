package domain

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrTaskNotFound is returned when no task has the requested id.
	ErrTaskNotFound = errors.New("task not found")
	// ErrTimeBeforeLastUpdate is returned when a status change is dated before the task's
	// last update, including the zero time.
	ErrTimeBeforeLastUpdate = errors.New("time is before the task's last update")
)

// TaskRepository stores tasks. Tasks it returns are copies: changing one does not change
// the stored task and cannot be saved. The only way to change a stored task's status is
// Update.
type TaskRepository interface {
	// Create stores a new open task created at now and returns it. It returns the error
	// from NewTask if the arguments are invalid.
	Create(ctx context.Context, title Title, owner OwnerID, now time.Time) (*Task, error)
	// Delete removes the task with the given id. It returns ErrTaskNotFound if there is
	// none.
	Delete(ctx context.Context, id TaskID) error
	// GetByID returns the task with the given id, or ErrTaskNotFound if there is none.
	GetByID(ctx context.Context, id TaskID) (*Task, error)
	// List returns every task in creation order, or an empty slice if there are none.
	List(ctx context.Context) ([]*Task, error)
	// Update moves the task with the given id to status at now and returns it. Moving a
	// task to the status it already has changes nothing, whatever now is. It returns
	// ErrUnknownStatus if status is neither Open nor Done, ErrTaskNotFound if there is no
	// such task, and ErrTimeBeforeLastUpdate if a change is dated before the task's last
	// update.
	Update(ctx context.Context, id TaskID, status Status, now time.Time) (*Task, error)
}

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
	// ErrTaskRequired is returned when a task is nil or has no identity, as a zero-value Task
	// does, or a TaskID is the zero value.
	ErrTaskRequired = errors.New("task is required")
)

// TaskRepository stores tasks and the audit of what is done to them. Tasks it takes and returns are copies: a caller changes a
// task through Task behaviors such as Complete and Reopen, then persists the change with
// Save. Changing a task without saving it does not change the stored task.
//
// Save is last-write-wins: the repository keeps no version, so a Save made from a stale
// copy overwrites a newer one. Optimistic concurrency is deliberately not implemented;
// see https://github.com/farooq-teqniqly/go-task-api/issues/8 for the conditions that
// call for adding it.
//
// Every method but GetForChange writes an audit entry for the Attempt it is given, in the same
// transaction as its read or change. If the entry cannot be written it returns an
// *AuditError, changes nothing and returns no task. A call that returns ErrTaskNotFound writes
// an entry saying whether the task was refused, being outside the scope or another owner's, or
// not found; a call that returns any other error writes none. Every method returns
// ErrAttemptRequired for a zero-value Attempt. AddOnce writes an entry only when it creates
// or replays.
//
// Every method returns the context's error, without touching storage, if ctx is done.
// Reads and deletes take a Scope: a task outside it is reported as ErrTaskNotFound, the
// same as a missing one, and a nil Scope or a SingleOwner without an owner is rejected with
// ErrOwnerIDRequired. A zero TaskID is rejected with ErrTaskRequired.
type TaskRepository interface {
	// Add stores a new task. It returns ErrTaskRequired if task is nil or has no id, and
	// ErrDuplicateTask if a task with that id is already stored.
	Add(ctx context.Context, task *Task, attempt Attempt) error
	// AddOnce is Add for a creation that the maker of attempt may repeat. It stores the key,
	// the task as created and the audit entry together, and remembers the key, per caller,
	// for IdempotencyKeyLifetime. A repeat within that time stores no task: it returns
	// Replayed, audited as such, if the request is the same, and KeyReused if not. While a
	// call with the caller's key is running, another returns CreationInProgress at once. It
	// returns ErrIdempotencyKeyRequired if a field of creation is zero.
	AddOnce(ctx context.Context, creation KeyedCreation, attempt Attempt) (KeyedOutcome, error)
	// Save replaces the stored task that has the same id and owner, last write wins. It
	// returns ErrTaskRequired if task is nil or has no id, and ErrTaskNotFound if there is
	// no such stored task, so it never recreates a deleted task.
	Save(ctx context.Context, task *Task, attempt Attempt) error
	// GetByID returns the task in scope with the given id, or ErrTaskNotFound if there is
	// none, and audits attempt either way.
	GetByID(ctx context.Context, scope Scope, id TaskID, attempt Attempt) (*Task, error)
	// GetForChange is GetByID for a caller about to change the task: the change's own write
	// audits attempt, so this audits it only when it returns ErrTaskNotFound.
	GetForChange(ctx context.Context, scope Scope, id TaskID, attempt Attempt) (*Task, error)
	// List returns the tasks in scope in the order they were added, or an empty slice if
	// there are none, and audits attempt.
	List(ctx context.Context, scope Scope, attempt Attempt) ([]*Task, error)
	// Delete removes the task in scope with the given id. It returns ErrTaskNotFound if
	// there is none.
	Delete(ctx context.Context, scope Scope, id TaskID, attempt Attempt) error
	// RecordRefusal records that attempt was refused for naming owner, whose tasks the caller
	// may not act on. It names no task. It returns ErrOwnerIDRequired if owner is the zero
	// value.
	RecordRefusal(ctx context.Context, owner OwnerID, attempt Attempt) error
	// RecordAttempt records an attempt that left task as it was, such as completing a done
	// task. It returns ErrTaskRequired if task is nil or has no id, and ErrTaskNotFound if the
	// task is no longer stored.
	RecordAttempt(ctx context.Context, task *Task, attempt Attempt) error
}

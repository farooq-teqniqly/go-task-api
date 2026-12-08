// Package domain holds the task-management context's entities and value objects.
package domain

import "time"

// Status is a task's completion state.
type Status int

const (
	// Open means the task still needs doing.
	Open Status = iota
	// Done means the task has been completed.
	Done
)

// Task is a to-do item owned by a single user. Its status changes only through Complete
// and Reopen.
type Task struct {
	id        TaskID
	title     Title
	status    Status
	ownerID   OwnerID
	createdAt time.Time
	updatedAt time.Time
}

// NewTask returns a new open task created at now. It returns ErrTitleRequired or
// ErrOwnerIDRequired if title or owner is a zero value rather than one built by its
// constructor.
func NewTask(title Title, owner OwnerID, now time.Time) (*Task, error) {
	if title.IsZero() {
		return nil, ErrTitleRequired
	}
	if owner.IsZero() {
		return nil, ErrOwnerIDRequired
	}
	return &Task{
		id:        NewTaskID(),
		title:     title,
		status:    Open,
		ownerID:   owner,
		createdAt: now,
		updatedAt: now,
	}, nil
}

// ID returns the task's identity.
func (t *Task) ID() TaskID { return t.id }

// Title returns the task's title.
func (t *Task) Title() Title { return t.title }

// OwnerID returns the id of the user who owns the task.
func (t *Task) OwnerID() OwnerID { return t.ownerID }

// Status returns whether the task is open or done.
func (t *Task) Status() Status { return t.status }

// CreatedAt returns when the task was created.
func (t *Task) CreatedAt() time.Time { return t.createdAt }

// UpdatedAt returns when the task last changed.
func (t *Task) UpdatedAt() time.Time { return t.updatedAt }

// Complete marks the task done at the given time. Completing a done task changes nothing,
// so a repeated request is safe.
func (t *Task) Complete(at time.Time) {
	if t.status == Done {
		return
	}
	t.status = Done
	t.updatedAt = at
}

// Reopen marks the task open again at the given time. Reopening an open task changes
// nothing, so a repeated request is safe.
func (t *Task) Reopen(at time.Time) {
	if t.status == Open {
		return
	}
	t.status = Open
	t.updatedAt = at
}

// Equals reports whether other is the same entity, compared by identity, not by value.
func (t *Task) Equals(other *Task) bool {
	if other == nil {
		return false
	}
	return t.id == other.id
}

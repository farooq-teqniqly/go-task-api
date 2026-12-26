// Package domain holds the task-management context's entities and value objects.
package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrCreatedAtRequired is returned by NewTask and RestoreTask when the creation time is the zero time.
	ErrCreatedAtRequired = errors.New("creation time is required")
	// ErrUnknownStatus is returned when a status is neither Open nor Done.
	ErrUnknownStatus = errors.New("unknown status")
)

// Status is a task's completion state.
type Status int

const (
	// Open means the task still needs doing.
	Open Status = iota
	// Done means the task has been completed.
	Done
)

// String returns the status name in lowercase, or Status(n) for an unknown value.
func (s Status) String() string {
	switch s {
	case Open:
		return "open"
	case Done:
		return "done"
	}
	return "Status(" + strconv.Itoa(int(s)) + ")"
}

// ParseStatus returns the status named s, ignoring case. It returns an error wrapping
// ErrUnknownStatus if s is neither "open" nor "done".
func ParseStatus(s string) (Status, error) {
	for _, status := range []Status{Open, Done} {
		if strings.EqualFold(s, status.String()) {
			return status, nil
		}
	}
	return 0, fmt.Errorf("%w: %q", ErrUnknownStatus, s)
}

// Task is a to-do item owned by a single user. Its status changes only through Complete
// and Reopen.
//
// Times are truncated to microseconds, the precision of a Postgres timestamptz, so a task
// reads back from any repository exactly as it was stored.
//
// Repositories copy a Task by value to keep stored state apart from the caller's pointer.
// That is safe only while every field is a value, so a field that holds a slice, map or
// pointer needs an explicit copy in each repository first.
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
// constructor, and ErrCreatedAtRequired if now is the zero time.
func NewTask(title Title, owner OwnerID, now time.Time) (*Task, error) {
	if title.IsZero() {
		return nil, ErrTitleRequired
	}
	if owner.IsZero() {
		return nil, ErrOwnerIDRequired
	}
	if now.IsZero() {
		return nil, ErrCreatedAtRequired
	}
	now = now.Truncate(time.Microsecond)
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

// Complete marks the task done at the given time. If at is before the task's last update,
// including the zero time, the last update time is used instead, so Complete never moves
// updatedAt backward. Completing a done task changes nothing, including updatedAt, so a
// repeated request is safe. It never fails.
func (t *Task) Complete(at time.Time) {
	if t.status == Done {
		return
	}
	t.status = Done
	t.touch(at)
}

// Reopen marks the task open again at the given time. If at is before the task's last
// update, including the zero time, the last update time is used instead, so Reopen never
// moves updatedAt backward. Reopening an open task changes nothing, including updatedAt,
// so a repeated request is safe. It never fails.
func (t *Task) Reopen(at time.Time) {
	if t.status == Open {
		return
	}
	t.status = Open
	t.touch(at)
}

func (t *Task) touch(at time.Time) {
	at = at.Truncate(time.Microsecond)
	if at.Before(t.updatedAt) {
		return
	}
	t.updatedAt = at
}

// Equals reports whether other is the same entity, compared by identity, not by value.
// A nil task or one not built by NewTask has no identity, so it equals nothing, not even
// itself.
func (t *Task) Equals(other *Task) bool {
	if t == nil || other == nil || t.id.IsZero() {
		return false
	}
	return t.id == other.id
}

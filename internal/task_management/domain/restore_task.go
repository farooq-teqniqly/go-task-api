package domain

import (
	"errors"
	"time"
)

var (
	// ErrTaskIDRequired is returned by RestoreTask when the id is the zero value.
	ErrTaskIDRequired = errors.New("task id is required")
	// ErrUpdatedAtRequired is returned by RestoreTask when the update time is the zero time.
	ErrUpdatedAtRequired = errors.New("update time is required")
	// ErrUpdatedAtBeforeCreatedAt is returned by RestoreTask when the update time precedes
	// the creation time.
	ErrUpdatedAtBeforeCreatedAt = errors.New("update time is before creation time")
)

// StoredTask holds the values a repository reads back for one task. It exists so
// RestoreTask takes one argument that reflects a stored row, not six loose ones.
type StoredTask struct {
	ID        TaskID
	Title     Title
	Status    Status
	OwnerID   OwnerID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RestoreTask rebuilds a task from values a repository read back from storage. Only
// repositories should call it; new tasks come from NewTask, and a task changes through
// Complete and Reopen. It returns the error for the first invalid value: ErrTaskIDRequired,
// ErrTitleRequired, ErrOwnerIDRequired, ErrUnknownStatus, ErrCreatedAtRequired,
// ErrUpdatedAtRequired, or ErrUpdatedAtBeforeCreatedAt.
func RestoreTask(s StoredTask) (*Task, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	return &Task{
		id:        s.ID,
		title:     s.Title,
		status:    s.Status,
		ownerID:   s.OwnerID,
		createdAt: s.CreatedAt,
		updatedAt: s.UpdatedAt,
	}, nil
}

func (s StoredTask) validate() error {
	switch {
	case s.ID.IsZero():
		return ErrTaskIDRequired
	case s.Title.IsZero():
		return ErrTitleRequired
	case s.OwnerID.IsZero():
		return ErrOwnerIDRequired
	case s.Status != Open && s.Status != Done:
		return ErrUnknownStatus
	case s.CreatedAt.IsZero():
		return ErrCreatedAtRequired
	case s.UpdatedAt.IsZero():
		return ErrUpdatedAtRequired
	case s.UpdatedAt.Before(s.CreatedAt):
		return ErrUpdatedAtBeforeCreatedAt
	}
	return nil
}

package domain

import (
	"errors"
	"fmt"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/domainid"
)

// ErrInvalidTaskID is returned when a string is not a well-formed task id.
var ErrInvalidTaskID = errors.New("invalid task id")

var taskIDPrefix = domainid.MustPrefix("TASK")

// TaskID uniquely identifies a task, e.g. TASK-7K2QXM9PZT. It always holds the canonical
// form, so two TaskIDs for the same id compare equal with ==. The zero value is not a
// valid id; check IsZero where a validated id is required.
type TaskID struct{ value string }

// NewTaskID returns a new random task id.
func NewTaskID() TaskID {
	return TaskID{value: domainid.New(taskIDPrefix)}
}

// ParseTaskID parses s as a task id, accepting lowercase and the Crockford substitutions
// O for 0 and I or L for 1. It returns an error wrapping ErrInvalidTaskID if s is not a
// well-formed task id.
func ParseTaskID(s string) (TaskID, error) {
	canonical, err := domainid.Parse(s, taskIDPrefix)
	if err != nil {
		return TaskID{}, fmt.Errorf("%w: %w", ErrInvalidTaskID, err)
	}
	return TaskID{value: canonical}, nil
}

// String returns the id in canonical form.
func (id TaskID) String() string { return id.value }

// IsZero reports whether id is the zero value, i.e. was not built by NewTaskID or
// ParseTaskID.
func (id TaskID) IsZero() bool { return id == TaskID{} }

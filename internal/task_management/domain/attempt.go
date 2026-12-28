package domain

import (
	"errors"
	"time"
)

var (
	// ErrCallerRequired is returned by NewAttempt when the caller is the zero value.
	ErrCallerRequired = errors.New("caller is required")
	// ErrUnknownAction is returned by NewAttempt when the action is not one of the Action
	// constants.
	ErrUnknownAction = errors.New("unknown action")
	// ErrAttemptTimeRequired is returned by NewAttempt when the time is the zero time.
	ErrAttemptTimeRequired = errors.New("attempt time is required")
	// ErrAttemptRequired is returned by a TaskRepository given a zero-value Attempt.
	ErrAttemptRequired = errors.New("attempt is required")
)

// Attempt is who tried to do what, and when. A TaskRepository records it in the audit, with
// the task it was made on if there is one. The zero value is not a valid attempt.
type Attempt struct {
	by     Caller
	action Action
	at     time.Time
}

// NewAttempt returns the attempt by caller to do action at the given time, truncated to
// microseconds as task times are. It returns ErrCallerRequired, ErrUnknownAction or
// ErrAttemptTimeRequired if that argument is invalid.
func NewAttempt(by Caller, action Action, at time.Time) (Attempt, error) {
	if by.id.IsZero() {
		return Attempt{}, ErrCallerRequired
	}
	if !action.isKnown() {
		return Attempt{}, ErrUnknownAction
	}
	if at.IsZero() {
		return Attempt{}, ErrAttemptTimeRequired
	}

	return Attempt{by: by, action: action, at: at.Truncate(time.Microsecond)}, nil
}

// By returns who made the attempt.
func (a Attempt) By() Caller { return a.by }

// Action returns what was attempted.
func (a Attempt) Action() Action { return a.action }

// At returns when it was attempted.
func (a Attempt) At() time.Time { return a.at }

// IsZero reports whether a is the zero value, i.e. was not built by NewAttempt.
func (a Attempt) IsZero() bool { return a == Attempt{} }

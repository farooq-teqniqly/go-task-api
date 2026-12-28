// Package domain holds the user-management context's model.
package domain

import (
	"errors"
	"fmt"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/domainid"
)

// ErrInvalidUserID is returned when a string is not a well-formed user id.
var ErrInvalidUserID = errors.New("invalid user id")

// userIDPrefix is also parsed by the task management context's OwnerID, which does not import
// this one; keep the two in step.
var userIDPrefix = domainid.MustPrefix("USER")

// UserID uniquely identifies a user, e.g. USER-7K2QXM9PZT. It always holds the canonical
// form, so two UserIDs for the same id compare equal with ==. The zero value is not a valid
// id; check IsZero where a validated id is required.
type UserID struct{ value string }

// NewUserID returns a new random user id.
func NewUserID() UserID { return UserID{value: domainid.New(userIDPrefix)} }

// ParseUserID parses s as a user id, accepting lowercase and the Crockford substitutions
// O for 0 and I or L for 1. It returns an error wrapping ErrInvalidUserID if s is not a
// well-formed user id.
func ParseUserID(s string) (UserID, error) {
	canonical, err := domainid.Parse(s, userIDPrefix)
	if err != nil {
		return UserID{}, fmt.Errorf("%w: %w", ErrInvalidUserID, err)
	}
	return UserID{value: canonical}, nil
}

// String returns the id in canonical form.
func (id UserID) String() string { return id.value }

// IsZero reports whether id is the zero value, i.e. was not built by NewUserID or
// ParseUserID.
func (id UserID) IsZero() bool { return id == UserID{} }

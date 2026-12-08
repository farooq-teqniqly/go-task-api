package domain

import (
	"errors"
	"fmt"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/domainid"
)

var (
	// ErrInvalidOwnerID is returned when a string is not a well-formed user id.
	ErrInvalidOwnerID = errors.New("invalid owner id")
	// ErrOwnerIDRequired is returned when a task is given a zero-value OwnerID.
	ErrOwnerIDRequired = errors.New("owner id is required")
)

// ownerIDPrefix matches the user management context's user ids. That context owns the
// format; keep the two in step.
var ownerIDPrefix = domainid.MustPrefix("USER")

// OwnerID identifies the user who owns a task, e.g. USER-7K2QXM9PZT. It always holds the
// canonical form. The zero value is not a valid id; check IsZero where a validated id is
// required.
type OwnerID struct{ value string }

// ParseOwnerID parses s as a user id, accepting lowercase and the Crockford substitutions
// O for 0 and I or L for 1. It returns an error wrapping ErrInvalidOwnerID if s is not a
// well-formed user id.
func ParseOwnerID(s string) (OwnerID, error) {
	canonical, err := domainid.Parse(s, ownerIDPrefix)
	if err != nil {
		return OwnerID{}, fmt.Errorf("%w: %w", ErrInvalidOwnerID, err)
	}
	return OwnerID{value: canonical}, nil
}

// String returns the id in canonical form.
func (id OwnerID) String() string { return id.value }

// IsZero reports whether id is the zero value, i.e. was not built by ParseOwnerID.
func (id OwnerID) IsZero() bool { return id == OwnerID{} }

package domain

import (
	"errors"
	"fmt"
)

// ErrInvalidRole is returned when a string does not name a role.
var ErrInvalidRole = errors.New("invalid role")

// Role is what a caller may do with tasks: administrator or subscriber. The zero value is not
// a valid role; check IsZero where a validated one is required.
// The user management context owns the role names, which this context does not import; keep
// the two in step.
type Role struct{ name string }

const administrator = "administrator"

// ParseRole returns the role called name. It returns an error wrapping ErrInvalidRole for any
// other name.
func ParseRole(name string) (Role, error) {
	switch name {
	case administrator, "subscriber":
		return Role{name: name}, nil
	default:
		return Role{}, fmt.Errorf("%w: %q", ErrInvalidRole, name)
	}
}

// String returns the role's name.
func (r Role) String() string { return r.name }

// IsZero reports whether r is the zero value.
func (r Role) IsZero() bool { return r == Role{} }

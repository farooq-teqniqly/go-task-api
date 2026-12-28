package domain

import (
	"errors"
	"slices"
)

// ErrNotExactlyOneRole is returned when a list of role names holds both roles or neither.
var ErrNotExactlyOneRole = errors.New("not exactly one role")

const (
	administratorRole = "administrator"
	subscriberRole    = "subscriber"
)

// Role is what a user is allowed to do: administrator or subscriber. The zero value is not a
// valid role; check IsZero where a validated one is required.
type Role struct{ name string }

// SelectRole returns the one role among names, which may hold other names too, such as the
// identity provider's own roles. It returns ErrNotExactlyOneRole if names holds both roles
// or neither.
func SelectRole(names []string) (Role, error) {
	isAdministrator := slices.Contains(names, administratorRole)
	if isAdministrator == slices.Contains(names, subscriberRole) {
		return Role{}, ErrNotExactlyOneRole
	}
	if isAdministrator {
		return Role{name: administratorRole}, nil
	}

	return Role{name: subscriberRole}, nil
}

// IsAdministrator reports whether r is the administrator role.
func (r Role) IsAdministrator() bool { return r.name == administratorRole }

// String returns the role's name.
func (r Role) String() string { return r.name }

// IsZero reports whether r is the zero value.
func (r Role) IsZero() bool { return r == Role{} }

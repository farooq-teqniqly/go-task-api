package domain

import "errors"

// ErrRoleRequired is returned when a caller is given a zero-value Role.
var ErrRoleRequired = errors.New("role is required")

// Caller is the signed-in user acting on tasks. It is this context's own view of a user, so
// that it need not import the user management context. The zero value is not a valid caller.
type Caller struct {
	id   OwnerID
	role Role
}

// NewCaller returns the caller with the given id and role. It returns ErrOwnerIDRequired or
// ErrRoleRequired if that argument is the zero value.
func NewCaller(id OwnerID, role Role) (Caller, error) {
	if id.IsZero() {
		return Caller{}, ErrOwnerIDRequired
	}
	if role.IsZero() {
		return Caller{}, ErrRoleRequired
	}

	return Caller{id: id, role: role}, nil
}

// ID returns the caller's user id, which owns the tasks they create.
func (c Caller) ID() OwnerID { return c.id }

// Role returns what the caller may do.
func (c Caller) Role() Role { return c.role }

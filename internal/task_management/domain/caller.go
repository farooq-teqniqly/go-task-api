package domain

import "errors"

// ErrRoleRequired is returned when a caller is given a zero-value Role.
var ErrRoleRequired = errors.New("role is required")

// Caller is the signed-in user acting on tasks. It is this context's own view of a user, so
// that it need not import the user management context. The zero value is not a valid caller.
type Caller struct {
	id    OwnerID
	email Email
	role  Role
}

// NewCaller returns the caller with the given id, email and role. It returns
// ErrOwnerIDRequired, ErrEmailRequired or ErrRoleRequired if that argument is the zero value.
func NewCaller(id OwnerID, email Email, role Role) (Caller, error) {
	if id.IsZero() {
		return Caller{}, ErrOwnerIDRequired
	}
	if email.IsZero() {
		return Caller{}, ErrEmailRequired
	}
	if role.IsZero() {
		return Caller{}, ErrRoleRequired
	}

	return Caller{id: id, email: email, role: role}, nil
}

// ID returns the caller's user id, which owns the tasks they create.
func (c Caller) ID() OwnerID { return c.id }

// Email returns the caller's email, for the audit.
func (c Caller) Email() Email { return c.email }

// Role returns what the caller may do.
func (c Caller) Role() Role { return c.role }

func (c Caller) isAdministrator() bool { return c.role.name == administrator }

// Scope returns the tasks the caller may act on: every task for an administrator, and only
// their own for anyone else.
func (c Caller) Scope() Scope {
	if c.isAdministrator() {
		return EveryOwner{}
	}

	return OwnedBy(c.id)
}

// ScopeTo returns the Scope of owner's tasks, and whether the caller may name that owner:
// an administrator may name anyone, everyone else only themself.
func (c Caller) ScopeTo(owner OwnerID) (Scope, bool) {
	if !c.isAdministrator() && owner != c.id {
		return nil, false
	}

	return OwnedBy(owner), true
}

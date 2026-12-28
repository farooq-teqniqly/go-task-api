package domain

import "context"

// UserDirectory says which users are known, so that a task is not created for nobody. The
// users themselves belong to the user management context; cmd/api adapts it to this.
type UserDirectory interface {
	// IsKnown reports whether id belongs to a known user. It returns ErrOwnerIDRequired if id
	// is the zero value.
	IsKnown(ctx context.Context, id OwnerID) (bool, error)
}

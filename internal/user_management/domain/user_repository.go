package domain

import (
	"context"
	"errors"
)

// ErrIdentityRequired is returned when a repository is given a zero-value Identity.
var ErrIdentityRequired = errors.New("identity is required")

// ErrEmailRequired is returned when a repository is given a zero-value Email.
var ErrEmailRequired = errors.New("email is required")

// UserRepository records the users the API has seen.
type UserRepository interface {
	// Record stores a sighting of identity with its current email and returns the outcome.
	// The first sighting creates the user (UserCreated); later ones return UserKnown with the
	// same id and replace the email.
	// It returns ErrIdentityRequired or ErrEmailRequired if that argument is the zero value.
	Record(ctx context.Context, identity Identity, email Email) (Recording, error)
}

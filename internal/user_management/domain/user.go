package domain

import "errors"

// ErrUserIDRequired is returned by NewUser when the id is the zero value.
var ErrUserIDRequired = errors.New("user id is required")

// User is a user the API has seen. The zero value is not a valid user.
type User struct {
	id    UserID
	email Email
}

// NewUser returns the user with the given id and latest email. It returns ErrUserIDRequired or
// ErrEmailRequired if that argument is the zero value.
func NewUser(id UserID, email Email) (User, error) {
	if id.IsZero() {
		return User{}, ErrUserIDRequired
	}
	if email.IsZero() {
		return User{}, ErrEmailRequired
	}

	return User{id: id, email: email}, nil
}

// ID returns the user's id.
func (u User) ID() UserID { return u.id }

// Email returns the user's email as last reported.
func (u User) Email() Email { return u.email }

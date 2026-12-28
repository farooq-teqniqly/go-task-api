package domain

import (
	"errors"
	"strings"
)

// ErrInvalidEmail is returned when an email address is blank.
var ErrInvalidEmail = errors.New("invalid email")

// Email is a user's email address as the identity provider last reported it. Every user has
// one. The zero value is not a valid email; check IsZero where a validated one is required.
type Email struct{ value string }

// NewEmail returns s as an Email, kept exactly as given. It returns an error wrapping
// ErrInvalidEmail if s is blank. The format is the identity provider's to check.
func NewEmail(s string) (Email, error) {
	if strings.TrimSpace(s) == "" {
		return Email{}, ErrInvalidEmail
	}
	return Email{value: s}, nil
}

// String returns the address.
func (e Email) String() string { return e.value }

// IsZero reports whether e is the zero value.
func (e Email) IsZero() bool { return e == Email{} }

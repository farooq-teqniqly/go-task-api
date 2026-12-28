package domain

import (
	"errors"
	"net/mail"
)

// ErrInvalidEmail is returned when a string is not a bare email address.
var ErrInvalidEmail = errors.New("invalid email")

// Email is a user's email address as the identity provider last reported it. Every user has
// one. The zero value is not a valid email; check IsZero where a validated one is required.
type Email struct{ value string }

// NewEmail returns s as an Email, kept exactly as given. It returns an error wrapping
// ErrInvalidEmail unless s is a bare address such as ada@example.com: no display name, angle
// brackets or surrounding space. It does not check that the address can receive mail.
func NewEmail(s string) (Email, error) {
	// ParseAddress also accepts forms such as "Ada <ada@example.com>", so require that the
	// address it found is the whole input.
	if parsed, err := mail.ParseAddress(s); err != nil || parsed.Address != s {
		return Email{}, ErrInvalidEmail
	}
	return Email{value: s}, nil
}

// String returns the address.
func (e Email) String() string { return e.value }

// IsZero reports whether e is the zero value.
func (e Email) IsZero() bool { return e == Email{} }

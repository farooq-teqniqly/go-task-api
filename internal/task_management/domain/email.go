package domain

import (
	"errors"
	"strings"
)

// ErrEmailRequired is returned when an email is blank or a zero value.
var ErrEmailRequired = errors.New("email is required")

// Email is a caller's email address, as audit entries record it. The user management context
// owns what makes an address valid, so this only requires one. The zero value is not a valid
// email.
type Email struct{ value string }

// NewEmail returns s as an Email, or ErrEmailRequired if s is blank.
func NewEmail(s string) (Email, error) {
	if strings.TrimSpace(s) == "" {
		return Email{}, ErrEmailRequired
	}

	return Email{value: s}, nil
}

// String returns the address.
func (e Email) String() string { return e.value }

// IsZero reports whether e is the zero value.
func (e Email) IsZero() bool { return e == Email{} }

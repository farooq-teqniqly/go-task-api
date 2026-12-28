package domain

import (
	"errors"
	"strings"
)

// ErrInvalidIdentity is returned when an issuer or subject is blank.
var ErrInvalidIdentity = errors.New("invalid identity")

// Identity is who an identity provider says a caller is: a subject at an issuer. The zero
// value is not a valid identity; check IsZero where a validated one is required.
type Identity struct{ issuer, subject string }

// NewIdentity returns the identity of subject at issuer. Both are kept exactly as given,
// because they are opaque and case sensitive. It returns an error wrapping ErrInvalidIdentity
// if either is blank.
func NewIdentity(issuer, subject string) (Identity, error) {
	if strings.TrimSpace(issuer) == "" || strings.TrimSpace(subject) == "" {
		return Identity{}, ErrInvalidIdentity
	}
	return Identity{issuer: issuer, subject: subject}, nil
}

// Issuer returns the identity provider that vouches for the subject.
func (i Identity) Issuer() string { return i.issuer }

// Subject returns the issuer's own id for the caller.
func (i Identity) Subject() string { return i.subject }

// IsZero reports whether i is the zero value.
func (i Identity) IsZero() bool { return i == Identity{} }

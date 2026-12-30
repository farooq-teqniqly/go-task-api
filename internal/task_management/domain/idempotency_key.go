package domain

import (
	"errors"
	"strings"
	"time"
)

// IdempotencyKeyLifetime is how long a key is remembered, counted from the creation it
// recorded. From then on the key is treated as absent.
const IdempotencyKeyLifetime = 24 * time.Hour

// MaxIdempotencyKeyLength is the maximum number of characters in an IdempotencyKey.
const MaxIdempotencyKeyLength = 255

var (
	// ErrInvalidIdempotencyKey is returned when a key is empty, too long or not printable
	// ASCII.
	ErrInvalidIdempotencyKey = errors.New("idempotency key must be 1 to 255 printable ASCII characters")
	// ErrIdempotencyKeyRequired is returned by a TaskRepository asked for a keyed creation
	// without a key, a request fingerprint or a way to make the task.
	ErrIdempotencyKeyRequired = errors.New("idempotency key, request and task are required")
)

// IdempotencyKey is the name a caller gives one creation so that repeating it creates
// nothing new. It belongs to the caller. The zero value is not a valid key.
type IdempotencyKey struct{ value string }

// NewIdempotencyKey returns s as a key, or ErrInvalidIdempotencyKey if s is not 1 to
// MaxIdempotencyKeyLength printable ASCII characters.
func NewIdempotencyKey(s string) (IdempotencyKey, error) {
	unprintable := func(r rune) bool { return r < ' ' || r > '~' }
	if s == "" || len(s) > MaxIdempotencyKeyLength || strings.ContainsFunc(s, unprintable) {
		return IdempotencyKey{}, ErrInvalidIdempotencyKey
	}

	return IdempotencyKey{value: s}, nil
}

// String returns the key text.
func (k IdempotencyKey) String() string { return k.value }

// IsZero reports whether k is the zero value, i.e. was not built by NewIdempotencyKey.
func (k IdempotencyKey) IsZero() bool { return k == IdempotencyKey{} }

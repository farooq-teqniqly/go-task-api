package domain

import (
	"crypto/sha256"
	"encoding/json"
)

// RequestFingerprint identifies what a creation asked for, to tell a retry from a different
// request under the same key. Two are == when the title and named owner are the same as sent.
// The zero value matches no request.
type RequestFingerprint struct{ sum [sha256.Size]byte }

// NewRequestFingerprint returns the fingerprint of a request for a task with title, for the
// named owner. A nil owner, one the request left out, differs from any name.
func NewRequestFingerprint(title string, owner *string) RequestFingerprint {
	// JSON keeps the two parts apart whatever they contain. Strings always marshal.
	encoded, _ := json.Marshal([]any{title, owner})

	return RequestFingerprint{sum: sha256.Sum256(encoded)}
}

// Bytes returns the fingerprint as bytes, for storage.
func (f RequestFingerprint) Bytes() []byte { return f.sum[:] }

// IsZero reports whether f is the zero value, i.e. was not built by NewRequestFingerprint.
func (f RequestFingerprint) IsZero() bool { return f == RequestFingerprint{} }

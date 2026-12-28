package http

import (
	"context"
	"errors"

	"github.com/coreos/go-oidc/v3/oidc"
)

// observedKeySet remembers how the signature check of one token went, because go-oidc
// flattens the key set's error into text.
type observedKeySet struct {
	inner      oidc.KeySet
	called     bool
	verified   bool
	fetchError error
}

// VerifySignature verifies with the wrapped key set and records the result.
func (k *observedKeySet) VerifySignature(ctx context.Context, jwt string) ([]byte, error) {
	k.called = true
	payload, err := k.inner.VerifySignature(ctx, jwt)
	k.verified = err == nil
	// The remote key set wraps the cause when it could not get the keys, and returns a
	// plain error when it has them and none matches the signature.
	if errors.Unwrap(err) != nil {
		k.fetchError = err
	}

	return payload, err
}

// reason names why verification failed with err.
func (k *observedKeySet) reason(err error) string {
	var expired *oidc.TokenExpiredError
	switch {
	case !k.called:
		return reasonMalformed
	case !k.verified:
		return reasonSignature
	case errors.As(err, &expired):
		return reasonExpired
	default:
		return reasonInvalidClaims
	}
}

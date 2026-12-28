// Package http is the user management context's HTTP adapter. Its Authenticator verifies the
// bearer token of a request with keys fetched from the identity provider, and its SignIn also
// records the caller as a user.
package http

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/problem"
)

var (
	// ErrInvalidConfig is returned by NewAuthenticator when a Config field is blank.
	ErrInvalidConfig = errors.New("issuer, audience and keys URL are all required")
	// ErrLoggerRequired is returned by NewAuthenticator when the logger is nil.
	ErrLoggerRequired = errors.New("logger is required")
	// ErrClockRequired is returned by NewAuthenticator when the clock is nil.
	ErrClockRequired = errors.New("clock is required")
)

// Config says which tokens an Authenticator accepts.
type Config struct {
	// Issuer is the exact iss claim a token must carry.
	Issuer string
	// Audience must be among a token's aud claim.
	Audience string
	// KeysURL is where the issuer publishes its signing keys. It is given rather than
	// discovered from Issuer, so the API can start while the issuer is down and can reach it
	// at another address than the one in its tokens.
	KeysURL string
}

// Authenticator turns a request's bearer token into a Caller, or rejects the request.
type Authenticator struct {
	config Config
	keys   oidc.KeySet
	logger *slog.Logger
}

// NewAuthenticator returns an Authenticator that accepts tokens for cfg. It fetches no keys:
// the first request that needs them does. now is the clock of the key cache: keys are
// fetched again after 10 minutes, and no more often than every 10 seconds, so a key the
// issuer adds or removes can take that long to be noticed. Keys that cannot be refreshed
// stay trusted.
func NewAuthenticator(cfg Config, logger *slog.Logger, now func() time.Time) (*Authenticator, error) {
	for _, value := range []string{cfg.Issuer, cfg.Audience, cfg.KeysURL} {
		if strings.TrimSpace(value) == "" {
			return nil, ErrInvalidConfig
		}
	}
	if logger == nil {
		return nil, ErrLoggerRequired
	}
	if now == nil {
		return nil, ErrClockRequired
	}

	return &Authenticator{config: cfg, keys: newExpiringKeySet(cfg.KeysURL, now), logger: logger}, nil
}

// Require runs next only for a request with an acceptable token, with the Caller in the
// request context. Any other request gets a problem response: 401 for a token that is
// missing or cannot be verified, 403 for a genuine one without exactly one role or without
// a valid email, and 503 when the signing keys cannot be fetched.
func (a *Authenticator) Require(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		caller, rejected := a.authenticate(r)
		if rejected != nil {
			a.reject(w, r, rejected)
			return
		}
		next.ServeHTTP(w, r.WithContext(newCallerContext(r.Context(), caller)))
	})
}

func (a *Authenticator) reject(w nethttp.ResponseWriter, r *nethttp.Request, rej *rejection) {
	a.logger.LogAttrs(r.Context(), rej.level, "request rejected", rej.attrs...)
	if rej.status == nethttp.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	problem.Write(w, r, rej.status, rej.detail)
}

func (a *Authenticator) authenticate(r *nethttp.Request) (Caller, *rejection) {
	scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || raw == "" {
		return Caller{}, unauthorized(reasonMissing)
	}

	token, rejected := a.verify(r.Context(), raw)
	if rejected != nil {
		return Caller{}, rejected
	}

	return callerFrom(token)
}

// verify checks the signature and expiry with go-oidc, then the issuer and audience here.
// go-oidc reports those two only as message text, which cannot be told apart reliably, so
// its own checks for them are switched off.
func (a *Authenticator) verify(ctx context.Context, raw string) (*oidc.IDToken, *rejection) {
	keys := &observedKeySet{inner: a.keys}
	verifier := oidc.NewVerifier(a.config.Issuer, keys, &oidc.Config{
		SkipIssuerCheck:   true,
		SkipClientIDCheck: true,
	})

	token, err := verifier.Verify(ctx, raw)
	if keys.fetchError != nil {
		return nil, unavailable(ctx, keys.fetchError)
	}
	if err != nil {
		return nil, unauthorized(keys.reason(err))
	}
	if token.Issuer != a.config.Issuer {
		return nil, unauthorized(reasonIssuer)
	}
	if !slices.Contains(token.Audience, a.config.Audience) {
		return nil, unauthorized(reasonAudience)
	}

	return token, nil
}

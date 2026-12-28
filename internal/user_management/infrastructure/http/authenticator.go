// Package http is the user management context's HTTP adapter. Its Authenticator verifies the
// bearer token of a request with keys fetched from the identity provider.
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
	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

// Why a token was refused with a 401, as logged. These are fixed strings rather than the
// library's messages, so nothing taken from the token reaches the log.
const (
	reasonMissing       = "missing token"
	reasonMalformed     = "malformed token"
	reasonSignature     = "bad signature"
	reasonExpired       = "expired"
	reasonIssuer        = "wrong issuer"
	reasonAudience      = "wrong audience"
	reasonInvalidClaims = "invalid claims"
)

// keyFetchTimeout bounds one fetch of the signing keys. It stays under the server's write
// timeout, so that a request held up by the fetch can still be answered.
const keyFetchTimeout = 5 * time.Second

var (
	// ErrInvalidConfig is returned by NewAuthenticator when a Config field is blank.
	ErrInvalidConfig = errors.New("issuer, audience and keys URL are all required")
	// ErrLoggerRequired is returned by NewAuthenticator when the logger is nil.
	ErrLoggerRequired = errors.New("logger is required")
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
// the first request that needs them does, and they are cached from then on.
func NewAuthenticator(cfg Config, logger *slog.Logger) (*Authenticator, error) {
	for _, value := range []string{cfg.Issuer, cfg.Audience, cfg.KeysURL} {
		if strings.TrimSpace(value) == "" {
			return nil, ErrInvalidConfig
		}
	}
	if logger == nil {
		return nil, ErrLoggerRequired
	}
	// go-oidc takes the HTTP client, like HttpClient in .NET, from the context.
	ctx := oidc.ClientContext(context.Background(), &nethttp.Client{Timeout: keyFetchTimeout})

	return &Authenticator{config: cfg, keys: oidc.NewRemoteKeySet(ctx, cfg.KeysURL), logger: logger}, nil
}

// rejection is the response to a request that is not let through, and its log entry.
type rejection struct {
	status int
	detail string
	level  slog.Level
	attrs  []slog.Attr
}

func unauthorized(reason string) *rejection {
	return &rejection{
		status: nethttp.StatusUnauthorized,
		detail: "a valid bearer token is required",
		level:  slog.LevelInfo,
		attrs:  []slog.Attr{slog.String("reason", reason)},
	}
}

// unavailable answers a request whose token could not be checked. A client that went away
// ends the wait for the keys too, and that is not a fault of the issuer.
func unavailable(ctx context.Context, cause error) *rejection {
	level := slog.LevelError
	if errors.Is(ctx.Err(), context.Canceled) {
		level = slog.LevelInfo
	}

	return &rejection{
		status: nethttp.StatusServiceUnavailable,
		detail: "the token cannot be checked right now",
		level:  level,
		attrs:  []slog.Attr{slog.Any("error", cause)},
	}
}

// forbidden refuses a genuine token that does not describe a usable user.
func forbidden(identity domain.Identity, detail string, cause error) *rejection {
	return &rejection{
		status: nethttp.StatusForbidden,
		detail: detail,
		level:  slog.LevelWarn,
		attrs:  []slog.Attr{slog.String("subject", identity.Subject()), slog.Any("error", cause)},
	}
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

// callerFrom reads the caller from a verified token's claims.
func callerFrom(token *oidc.IDToken) (Caller, *rejection) {
	var claims struct {
		Email       any
		RealmAccess struct{ Roles []string } `json:"realm_access"`
	}
	if err := token.Claims(&claims); err != nil {
		return Caller{}, unauthorized(reasonInvalidClaims)
	}
	identity, err := domain.NewIdentity(token.Issuer, token.Subject)
	if err != nil {
		return Caller{}, unauthorized(reasonInvalidClaims)
	}
	role, err := domain.SelectRole(claims.RealmAccess.Roles)
	if err != nil {
		return Caller{}, forbidden(identity, "the token must carry exactly one of the administrator and subscriber roles", err)
	}
	// A claim that is missing or not a string leaves address empty, which NewEmail refuses.
	address, _ := claims.Email.(string)
	email, err := domain.NewEmail(address)
	if err != nil {
		return Caller{}, forbidden(identity, "the token must carry a valid email address", err)
	}

	return Caller{Identity: identity, Email: email, Role: role}, nil
}

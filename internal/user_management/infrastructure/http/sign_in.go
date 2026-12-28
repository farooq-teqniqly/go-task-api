package http

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/logcontext"
	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/problem"
	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

var (
	// ErrAuthenticatorRequired is returned by NewSignIn when the authenticator is nil.
	ErrAuthenticatorRequired = errors.New("authenticator is required")
	// ErrUserRepositoryRequired is returned by NewSignIn when the repository is nil.
	ErrUserRepositoryRequired = errors.New("user repository is required")
)

// User is a signed-in caller who has been recorded, so has an id of the API's own.
type User struct {
	ID domain.UserID
	// Email is the one the caller's token carries now.
	Email domain.Email
	Role  domain.Role
}

type userKey struct{}

// UserFromContext returns the user that SignIn.Require stored in ctx, and false if there is
// none.
func UserFromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userKey{}).(User)

	return user, ok
}

// SignIn lets a request through only for a caller with an acceptable token, whom it records
// as a user.
type SignIn struct {
	auth  *Authenticator
	users domain.UserRepository
}

// NewSignIn returns a SignIn that verifies tokens with auth and records users in users. It
// returns ErrAuthenticatorRequired or ErrUserRepositoryRequired if that argument is nil.
func NewSignIn(auth *Authenticator, users domain.UserRepository) (*SignIn, error) {
	if auth == nil {
		return nil, ErrAuthenticatorRequired
	}
	if users == nil {
		return nil, ErrUserRepositoryRequired
	}

	return &SignIn{auth: auth, users: users}, nil
}

// Require runs next only for a request that Authenticator.Require accepts, with the recorded
// User in the request context and its id on the request's log entries. A request whose user
// cannot be recorded gets a 500 problem response.
func (s *SignIn) Require(next nethttp.Handler) nethttp.Handler {
	return s.auth.Require(s.record(next))
}

// record runs behind Authenticator.Require, which puts the Caller in the context.
func (s *SignIn) record(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		ctx := r.Context()
		caller, _ := CallerFromContext(ctx)
		recording, err := s.users.Record(ctx, caller.Identity, caller.Email)
		if err != nil {
			s.recordFailed(w, r, err)
			return
		}

		id := recording.UserID()
		logcontext.Add(ctx, slog.String("user_id", id.String()))
		if _, created := recording.(domain.UserCreated); created {
			s.auth.logger.InfoContext(ctx, "new user recorded")
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, userKey{}, User{ID: id, Email: caller.Email, Role: caller.Role})))
	})
}

// recordFailed answers a request whose user could not be recorded. A client that went away
// ends the query too, and that is not a fault of the server.
func (s *SignIn) recordFailed(w nethttp.ResponseWriter, r *nethttp.Request, err error) {
	if answeredCancelled(w, r, s.auth.logger, err) {
		return
	}
	s.auth.logger.ErrorContext(r.Context(), "recording the user failed", "error", err)
	problem.Write(w, r, nethttp.StatusInternalServerError, problem.InternalDetail)
}

// answeredCancelled answers a request that failed with err only because the client went away,
// which is not a fault of the server, and reports whether it did.
func answeredCancelled(w nethttp.ResponseWriter, r *nethttp.Request, logger *slog.Logger, err error) bool {
	// Both must hold: a store that cancels its own work while the request is live is a fault.
	if !errors.Is(err, context.Canceled) || !errors.Is(r.Context().Err(), context.Canceled) {
		return false
	}
	logger.InfoContext(r.Context(), "request cancelled", "method", r.Method, "path", r.URL.Path)
	problem.Write(w, r, nethttp.StatusServiceUnavailable, "the request was cancelled")

	return true
}

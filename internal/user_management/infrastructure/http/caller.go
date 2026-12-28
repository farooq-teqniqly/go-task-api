package http

import (
	"context"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

// Caller is who a verified token says is calling. It has not been matched to a stored user.
type Caller struct {
	Identity domain.Identity
	Email    domain.Email
	Role     domain.Role
}

type callerKey struct{}

func newCallerContext(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

// CallerFromContext returns the caller that Authenticator.Require stored in ctx, and false
// if there is none. It plays the role of HttpContext.User in ASP.NET.
func CallerFromContext(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(callerKey{}).(Caller)

	return caller, ok
}

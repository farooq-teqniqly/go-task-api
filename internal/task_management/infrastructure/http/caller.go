package http

import (
	"context"
	"errors"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

// errNoCaller means the routes were served without anything putting a caller in the context,
// which is a wiring fault rather than something a client can cause.
var errNoCaller = errors.New("no caller in the request context")

type callerKey struct{}

// NewContext returns a copy of ctx that says caller is making the request. TaskHandler's
// routes need it: whatever authenticates a request calls this first.
func NewContext(ctx context.Context, caller domain.Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

func callerFrom(ctx context.Context) (domain.Caller, error) {
	caller, ok := ctx.Value(callerKey{}).(domain.Caller)
	if !ok {
		return domain.Caller{}, errNoCaller
	}

	return caller, nil
}

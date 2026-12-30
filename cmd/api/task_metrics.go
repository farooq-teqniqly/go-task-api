package main

import (
	"context"
	"errors"

	"github.com/getsentry/sentry-go"
	"github.com/getsentry/sentry-go/attribute"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const (
	succeededOutcome = "success"
	notFoundOutcome  = "not_found"
	refusedOutcome   = "refused"
	errorOutcome     = "error"
	replayedOutcome  = "replayed"
)

// meteredStore is a store that counts what is done to tasks, as tasks.operations. It
// decorates the task repository here, so that task_management does not import Sentry.
type meteredStore struct{ store }

// Add counts the store's Add.
func (s meteredStore) Add(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	err := s.store.Add(ctx, task, attempt)
	countResult(ctx, attempt, err)

	return err
}

// AddOnce counts a keyed creation as a success or a replay, and a failure of the store as an
// error. A reused key and a creation still in progress are not counted, and neither is an
// error from making the task, which an unkeyed creation meets before it reaches the store.
func (s meteredStore) AddOnce(ctx context.Context, creation domain.KeyedCreation,
	attempt domain.Attempt,
) (domain.KeyedOutcome, error) {
	var newErr error
	if makeTask := creation.New; makeTask != nil {
		creation.New = func(ctx context.Context) (*domain.Task, error) {
			var task *domain.Task
			task, newErr = makeTask(ctx)

			return task, newErr
		}
	}

	outcome, err := s.store.AddOnce(ctx, creation, attempt)
	switch outcome.(type) {
	case domain.Created:
		countOperation(ctx, attempt, succeededOutcome)
	case domain.Replayed:
		countOperation(ctx, attempt, replayedOutcome)
	}
	if err != nil && (newErr == nil || !errors.Is(err, newErr)) {
		countResult(ctx, attempt, err)
	}

	return outcome, err
}

// Save counts the store's Save.
func (s meteredStore) Save(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	err := s.store.Save(ctx, task, attempt)
	countResult(ctx, attempt, err)

	return err
}

// GetByID counts the store's GetByID.
func (s meteredStore) GetByID(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	task, err := s.store.GetByID(ctx, scope, id, attempt)
	countResult(ctx, attempt, err)

	return task, err
}

// GetForChange counts the store's GetForChange only when it fails: a successful one is
// followed by a write that is counted.
func (s meteredStore) GetForChange(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	task, err := s.store.GetForChange(ctx, scope, id, attempt)
	if err != nil {
		countResult(ctx, attempt, err)
	}

	return task, err
}

// List counts the store's List.
func (s meteredStore) List(ctx context.Context, scope domain.Scope, attempt domain.Attempt) ([]*domain.Task, error) {
	tasks, err := s.store.List(ctx, scope, attempt)
	countResult(ctx, attempt, err)

	return tasks, err
}

// Delete counts the store's Delete.
func (s meteredStore) Delete(ctx context.Context, scope domain.Scope, id domain.TaskID, attempt domain.Attempt) error {
	err := s.store.Delete(ctx, scope, id, attempt)
	countResult(ctx, attempt, err)

	return err
}

// RecordRefusal counts a refusal, or an error if it could not be recorded.
func (s meteredStore) RecordRefusal(ctx context.Context, owner domain.OwnerID, attempt domain.Attempt) error {
	err := s.store.RecordRefusal(ctx, owner, attempt)
	outcome := refusedOutcome
	if err != nil {
		outcome = errorOutcome
	}
	if !clientWentAway(ctx, err) {
		countOperation(ctx, attempt, outcome)
	}

	return err
}

// RecordAttempt counts the store's RecordAttempt.
func (s meteredStore) RecordAttempt(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	err := s.store.RecordAttempt(ctx, task, attempt)
	countResult(ctx, attempt, err)

	return err
}

// countResult counts an operation by the error it ended with, unless the client went away.
func countResult(ctx context.Context, attempt domain.Attempt, err error) {
	if !clientWentAway(ctx, err) {
		countOperation(ctx, attempt, outcomeOf(err))
	}
}

// clientWentAway reports whether err only says that the request was canceled, which is not a
// server fault. It follows the task handlers' rule: an audit entry cut short is still a fault.
func clientWentAway(ctx context.Context, err error) bool {
	var auditErr *domain.AuditError

	return !errors.As(err, &auditErr) &&
		errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled)
}

func outcomeOf(err error) string {
	switch {
	case err == nil:
		return succeededOutcome
	case errors.Is(err, domain.ErrTaskNotFound):
		return notFoundOutcome
	default:
		return errorOutcome
	}
}

// countOperation counts one operation. The meter takes ctx's hub, whose scope adds the
// signed-in user's id.
func countOperation(ctx context.Context, attempt domain.Attempt, outcome string) {
	sentry.NewMeter(ctx).Count("tasks.operations", 1, sentry.WithAttributes(
		attribute.String("action", attempt.Action().String()),
		attribute.String("outcome", outcome)))
}

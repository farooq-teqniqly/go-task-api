package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const succeeded = "success"

// audited runs change and writes the audit entry for attempt on task id in one transaction,
// so neither happens without the other. change returns the id of the task's owner.
func (r *TaskRepository) audited(ctx context.Context, id domain.TaskID, attempt domain.Attempt,
	change func(pgx.Tx) (string, error),
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return &domain.AuditError{Action: attempt.Action(), TaskID: id, Err: fmt.Errorf("beginning a transaction: %w", err)}
	}
	// The error is ignored: after a commit there is nothing to roll back, and otherwise the
	// error already being returned is the one that matters.
	defer func() { _ = tx.Rollback(ctx) }()

	owner, err := change(tx)
	if err != nil {
		return err
	}

	by := attempt.By()
	_, err = tx.Exec(ctx,
		"INSERT INTO "+Schema+".audit_entries (actor_id, actor_email, action, task_id, task_owner_id, occurred_at, outcome) "+
			"VALUES ($1, $2, $3, $4, $5, $6, $7)",
		by.ID().String(), by.Email().String(), attempt.Action().String(), id.String(), owner, attempt.At(), succeeded)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return &domain.AuditError{Action: attempt.Action(), TaskID: id, Err: err}
	}

	return nil
}

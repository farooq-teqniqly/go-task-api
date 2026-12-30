package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const (
	succeeded = "success"
	refused   = "refused"
	notFound  = "not_found"
	replayed  = "replayed"
)

// errRefused is how work tells audited that the attempt was refused before reaching a task.
var errRefused = errors.New("refused")

// auditEntry is what an entry says beyond the attempt itself. A zero taskID means it names no
// task, and an empty owner that it is not about one owner's tasks.
type auditEntry struct {
	taskID  domain.TaskID
	owner   string
	outcome string
}

// audited runs work and writes the audit entry for attempt on task id in one transaction,
// so neither happens without the other. work returns the id of the task's owner. If it
// returns domain.ErrTaskNotFound, which must mean it changed nothing, the entry records that
// the task was refused or not found, and audited returns that error once it is written. If it
// returns errRefused, the entry records a refusal and audited returns nil.
func (r *TaskRepository) audited(ctx context.Context, id domain.TaskID, attempt domain.Attempt,
	work func(pgx.Tx) (string, error),
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return &domain.AuditError{Action: attempt.Action(), TaskID: id, Err: fmt.Errorf("beginning a transaction: %w", err)}
	}
	// The error is ignored: after a commit there is nothing to roll back, and otherwise the
	// error already being returned is the one that matters.
	defer func() { _ = tx.Rollback(ctx) }()

	entry := auditEntry{taskID: id, outcome: succeeded}
	entry.owner, err = work(tx)
	var missed error
	switch {
	case errors.Is(err, domain.ErrTaskNotFound):
		missed = err
		entry, err = missedEntry(ctx, tx, id)
	case errors.Is(err, errRefused):
		entry.outcome, err = refused, nil
	}
	if err != nil {
		return err
	}

	if err := writeEntry(ctx, tx, attempt, entry); err != nil {
		return &domain.AuditError{Action: attempt.Action(), TaskID: id, Err: err}
	}

	return missed
}

// RecordRefusal audits that attempt was refused for naming owner. It returns
// domain.ErrOwnerIDRequired if owner is the zero value.
func (r *TaskRepository) RecordRefusal(ctx context.Context, owner domain.OwnerID, attempt domain.Attempt) error {
	if err := checkAttempt(ctx, attempt); err != nil {
		return err
	}
	if owner.IsZero() {
		return domain.ErrOwnerIDRequired
	}

	return r.audited(ctx, domain.TaskID{}, attempt, func(pgx.Tx) (string, error) {
		return owner.String(), errRefused
	})
}

// missedEntry is the entry for a task the caller could not reach: refused, naming its real
// owner, if it is stored, and not found otherwise. The caller is told the same either way.
func missedEntry(ctx context.Context, tx pgx.Tx, id domain.TaskID) (auditEntry, error) {
	entry := auditEntry{taskID: id, outcome: refused}
	err := tx.QueryRow(ctx, "SELECT owner_id FROM "+Schema+".tasks WHERE id = $1", id.String()).Scan(&entry.owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return auditEntry{taskID: id, outcome: notFound}, nil
	}
	if err != nil {
		return auditEntry{}, fmt.Errorf("finding the owner of task %s: %w", id, err)
	}

	return entry, nil
}

// writeEntry writes the entry and commits tx.
func writeEntry(ctx context.Context, tx pgx.Tx, attempt domain.Attempt, entry auditEntry) error {
	by := attempt.By()
	_, err := tx.Exec(ctx,
		"INSERT INTO "+Schema+".audit_entries (actor_id, actor_email, action, task_id, task_owner_id, occurred_at, outcome) "+
			"VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7)",
		by.ID().String(), by.Email().String(), attempt.Action().String(), entry.taskID.String(), entry.owner,
		attempt.At(), entry.outcome)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

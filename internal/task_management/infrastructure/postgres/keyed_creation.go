package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

// AddOnce stores the task that creation makes, unless the caller of attempt has already used
// its key. See domain.TaskRepository for the outcomes.
//
// The key is locked by a transaction-level try-lock, so nothing records that a call is in
// progress: the lock goes with the transaction, however it ends. creation.New runs inside
// that transaction and may itself use the pool, so AddOnce never takes the pool's last
// connection; with a pool of one there is none to spare.
func (r *TaskRepository) AddOnce(ctx context.Context, creation domain.KeyedCreation,
	attempt domain.Attempt,
) (domain.KeyedOutcome, error) {
	if err := checkAttempt(ctx, attempt); err != nil {
		return nil, err
	}
	if creation.Key.IsZero() || creation.Request.IsZero() || creation.New == nil {
		return nil, domain.ErrIdempotencyKeyRequired
	}

	select {
	case r.keyed <- struct{}{}:
		defer func() { <-r.keyed }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, &domain.AuditError{Action: attempt.Action(), Err: fmt.Errorf("beginning a transaction: %w", err)}
	}
	// The error is ignored for the same reason as in audited.
	defer func() { _ = tx.Rollback(ctx) }()

	caller := attempt.By().ID().String()
	var locked bool
	// The caller id has a fixed length, so no two pairs make the same string.
	err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))",
		"idempotency:"+caller+":"+creation.Key.String()).Scan(&locked)
	if err != nil {
		return nil, fmt.Errorf("locking the idempotency key: %w", err)
	}
	if !locked {
		return domain.CreationInProgress{}, nil
	}

	stored, request, err := findKey(ctx, tx, caller, creation.Key, attempt.At())
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return createKeyed(ctx, tx, creation, attempt)
	case err != nil:
		return nil, fmt.Errorf("looking up the idempotency key: %w", err)
	case !bytes.Equal(request, creation.Request.Bytes()):
		return domain.KeyReused{}, nil
	}

	entry := auditEntry{taskID: stored.ID(), owner: stored.OwnerID().String(), outcome: replayed}
	if err := writeEntry(ctx, tx, attempt, entry); err != nil {
		return nil, &domain.AuditError{Action: attempt.Action(), TaskID: stored.ID(), Err: err}
	}

	return domain.Replayed{Task: stored}, nil
}

// prefixed scans a row's first column into first, and the rest as scanTask asks.
type prefixed struct {
	row   pgx.Row
	first any
}

func (p prefixed) Scan(dest ...any) error { return p.row.Scan(append([]any{p.first}, dest...)...) }

// findKey returns the task and request stored under the caller's key, or pgx.ErrNoRows if
// there is none that is still live at the given time.
func findKey(ctx context.Context, tx pgx.Tx, caller string, key domain.IdempotencyKey,
	at time.Time,
) (*domain.Task, []byte, error) {
	var request []byte
	row := tx.QueryRow(ctx,
		"SELECT request_hash, task_id, title, status, owner_id, created_at, updated_at FROM "+Schema+
			".idempotency_keys WHERE caller_id = $1 AND key = $2 AND created_at > $3",
		caller, key.String(), expiredBy(at))
	task, err := scanTask(prefixed{row: row, first: &request})

	return task, request, err
}

// expiredBy is the latest creation time whose key has expired at the given time.
func expiredBy(at time.Time) time.Time { return at.Add(-domain.IdempotencyKeyLifetime) }

func createKeyed(ctx context.Context, tx pgx.Tx, creation domain.KeyedCreation,
	attempt domain.Attempt,
) (domain.KeyedOutcome, error) {
	task, err := creation.New(ctx)
	if err != nil {
		return nil, err
	}
	if task == nil || task.ID().IsZero() {
		return nil, domain.ErrTaskRequired
	}

	if err := insertTask(ctx, tx, task); err != nil {
		return nil, err
	}
	// An expired key that the sweep has not reached yet is overwritten.
	_, err = tx.Exec(ctx,
		"INSERT INTO "+Schema+".idempotency_keys "+
			"(caller_id, key, request_hash, task_id, title, status, owner_id, created_at, updated_at) "+
			"VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) "+
			"ON CONFLICT (caller_id, key) DO UPDATE SET request_hash = EXCLUDED.request_hash, task_id = EXCLUDED.task_id, "+
			"title = EXCLUDED.title, status = EXCLUDED.status, owner_id = EXCLUDED.owner_id, "+
			"created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at",
		attempt.By().ID().String(), creation.Key.String(), creation.Request.Bytes(), task.ID().String(),
		task.Title().String(), task.Status().String(), task.OwnerID().String(), task.CreatedAt(), task.UpdatedAt())
	if err != nil {
		return nil, fmt.Errorf("storing the idempotency key: %w", err)
	}

	entry := auditEntry{taskID: task.ID(), owner: task.OwnerID().String(), outcome: succeeded}
	if err := writeEntry(ctx, tx, attempt, entry); err != nil {
		return nil, &domain.AuditError{Action: attempt.Action(), TaskID: task.ID(), Err: err}
	}

	return domain.Created{Task: task}, nil
}

// DeleteExpiredKeys deletes the idempotency keys whose lifetime has ended at now, with the
// responses stored under them.
func (r *TaskRepository) DeleteExpiredKeys(ctx context.Context, now time.Time) error {
	_, err := r.pool.Exec(ctx, "DELETE FROM "+Schema+".idempotency_keys WHERE created_at <= $1", expiredBy(now))
	if err != nil {
		return fmt.Errorf("deleting expired idempotency keys: %w", err)
	}

	return nil
}

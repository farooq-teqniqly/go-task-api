// Package postgres holds the task-management context's PostgreSQL repository and its migrations.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const uniqueViolation = "23505"

var _ domain.TaskRepository = (*TaskRepository)(nil)

// TaskRepository is a domain.TaskRepository backed by Postgres. It is safe for concurrent use.
// Tasks it takes and returns are copies, so changing one does not change the stored task
// until it is passed to Save.
type TaskRepository struct {
	pool *pgxpool.Pool
	// keyed holds a slot for each AddOnce that may run at once.
	keyed chan struct{}
}

// NewTaskRepository returns a repository that uses pool, whose Schema must already be migrated.
// The caller owns pool and closes it.
func NewTaskRepository(pool *pgxpool.Pool) *TaskRepository {
	slots := max(1, pool.Config().MaxConns-1)

	return &TaskRepository{pool: pool, keyed: make(chan struct{}, slots)}
}

// Ping reports whether the database answers, for the API's readiness check.
func (r *TaskRepository) Ping(ctx context.Context) error { return r.pool.Ping(ctx) }

// Add stores task and audits attempt. It returns domain.ErrTaskRequired if task is nil or has no id, and
// domain.ErrDuplicateTask if a task with that id is already stored.
func (r *TaskRepository) Add(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if err := checkWrite(ctx, task, attempt); err != nil {
		return err
	}

	return r.audited(ctx, task.ID(), attempt, func(tx pgx.Tx) (string, error) {
		return task.OwnerID().String(), insertTask(ctx, tx, task)
	})
}

func insertTask(ctx context.Context, tx pgx.Tx, task *domain.Task) error {
	_, err := tx.Exec(ctx,
		"INSERT INTO "+Schema+".tasks (id, title, status, owner_id, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6)",
		task.ID().String(), task.Title().String(), task.Status().String(), task.OwnerID().String(),
		task.CreatedAt(), task.UpdatedAt())
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return domain.ErrDuplicateTask
	}
	if err != nil {
		return fmt.Errorf("adding task %s: %w", task.ID(), err)
	}
	return nil
}

// Save replaces the stored task that has the same id and owner, last write wins, and audits
// attempt. It returns
// domain.ErrTaskRequired if task is nil or has no id, and domain.ErrTaskNotFound if there is
// no such stored task, so a deleted task is never recreated. The creation time never changes.
func (r *TaskRepository) Save(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if err := checkWrite(ctx, task, attempt); err != nil {
		return err
	}

	return r.audited(ctx, task.ID(), attempt, func(tx pgx.Tx) (string, error) {
		return task.OwnerID().String(), updateTask(ctx, tx, task)
	})
}

// RecordAttempt audits an attempt that left task as it was. It returns domain.ErrTaskRequired
// if task is nil or has no id, and domain.ErrTaskNotFound if the task has been deleted since
// it was read, so that no success is recorded after its deletion.
func (r *TaskRepository) RecordAttempt(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if err := checkWrite(ctx, task, attempt); err != nil {
		return err
	}

	return r.audited(ctx, task.ID(), attempt, func(tx pgx.Tx) (string, error) {
		return task.OwnerID().String(), holdTask(ctx, tx, task)
	})
}

// holdTask checks that task is still stored, and keeps it from being deleted until tx ends.
func holdTask(ctx context.Context, tx pgx.Tx, task *domain.Task) error {
	tag, err := tx.Exec(ctx, "SELECT 1 FROM "+Schema+".tasks WHERE id = $1 AND owner_id = $2 FOR SHARE",
		task.ID().String(), task.OwnerID().String())
	if err != nil {
		return fmt.Errorf("checking task %s: %w", task.ID(), err)
	}
	return requireOneRow(tag)
}

func updateTask(ctx context.Context, tx pgx.Tx, task *domain.Task) error {
	tag, err := tx.Exec(ctx,
		"UPDATE "+Schema+".tasks SET title = $3, status = $4, updated_at = $5 WHERE id = $1 AND owner_id = $2",
		task.ID().String(), task.OwnerID().String(), task.Title().String(), task.Status().String(),
		task.UpdatedAt())
	if err != nil {
		return fmt.Errorf("saving task %s: %w", task.ID(), err)
	}
	return requireOneRow(tag)
}

// Delete removes the task in scope with the given id and audits attempt. It returns
// domain.ErrOwnerIDRequired if scope names no owner and domain.ErrTaskNotFound if there is no
// such task.
func (r *TaskRepository) Delete(ctx context.Context, scope domain.Scope, id domain.TaskID, attempt domain.Attempt) error {
	condition, args, err := oneTaskCondition(ctx, scope, attempt, id)
	if err != nil {
		return err
	}

	return r.audited(ctx, id, attempt, func(tx pgx.Tx) (string, error) {
		var owner string
		err := tx.QueryRow(ctx, "DELETE FROM "+Schema+".tasks WHERE id = $1 AND "+condition+" RETURNING owner_id", args...).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrTaskNotFound
		}
		if err != nil {
			return "", fmt.Errorf("deleting task %s: %w", id, err)
		}
		return owner, nil
	})
}

// GetByID returns the task in scope with the given id and audits attempt. It returns
// domain.ErrOwnerIDRequired if scope names no owner and domain.ErrTaskNotFound if there is no
// such task.
func (r *TaskRepository) GetByID(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	condition, args, err := oneTaskCondition(ctx, scope, attempt, id)
	if err != nil {
		return nil, err
	}

	var task *domain.Task
	err = r.audited(ctx, id, attempt, func(tx pgx.Tx) (string, error) {
		var err error
		if task, err = findTask(ctx, tx, id, condition, args); err != nil {
			return "", err
		}
		return task.OwnerID().String(), nil
	})
	if err != nil {
		return nil, err
	}
	return task, nil
}

// GetForChange returns the task in scope with the given id. It audits attempt only if there
// is none: otherwise the write that follows does that. It returns domain.ErrOwnerIDRequired if scope names no owner
// and domain.ErrTaskNotFound if there is no such task.
func (r *TaskRepository) GetForChange(ctx context.Context, scope domain.Scope, id domain.TaskID,
	attempt domain.Attempt,
) (*domain.Task, error) {
	condition, args, err := oneTaskCondition(ctx, scope, attempt, id)
	if err != nil {
		return nil, err
	}

	task, err := findTask(ctx, r.pool, id, condition, args)
	if errors.Is(err, domain.ErrTaskNotFound) {
		return nil, r.audited(ctx, id, attempt, func(pgx.Tx) (string, error) {
			return "", domain.ErrTaskNotFound
		})
	}
	return task, err
}

// querier is what a pool and a transaction share for reading one row.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func findTask(ctx context.Context, db querier, id domain.TaskID, condition string, args []any) (*domain.Task, error) {
	task, err := scanTask(db.QueryRow(ctx, "SELECT "+columns+" FROM "+Schema+".tasks WHERE id = $1 AND "+condition, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting task %s: %w", id, err)
	}
	return task, nil
}

// List returns the tasks in scope in the order they were added, or an empty slice if there are
// none, and audits attempt. It returns domain.ErrOwnerIDRequired if scope names no owner.
func (r *TaskRepository) List(ctx context.Context, scope domain.Scope, attempt domain.Attempt) ([]*domain.Task, error) {
	condition, args, err := readCondition(ctx, scope, attempt)
	if err != nil {
		return nil, err
	}
	var owner string
	if single, ok := scope.(domain.SingleOwner); ok {
		owner = single.Owner().String()
	}

	var tasks []*domain.Task
	err = r.audited(ctx, domain.TaskID{}, attempt, func(tx pgx.Tx) (string, error) {
		var err error
		tasks, err = queryTasks(ctx, tx, condition, args)
		return owner, err
	})
	if err != nil {
		return nil, err
	}
	return tasks, nil
}

func queryTasks(ctx context.Context, tx pgx.Tx, condition string, args []any) ([]*domain.Task, error) {
	rows, err := tx.Query(ctx, "SELECT "+columns+" FROM "+Schema+".tasks WHERE "+condition+" ORDER BY seq", args...)
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	defer rows.Close()

	tasks := make([]*domain.Task, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("listing tasks: %w", err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	return tasks, nil
}

// oneTaskCondition is readCondition for the task with the given id. It rejects a zero id, so
// that no entry is written about no task.
func oneTaskCondition(ctx context.Context, scope domain.Scope, attempt domain.Attempt, id domain.TaskID) (string, []any, error) {
	condition, args, err := readCondition(ctx, scope, attempt, id.String())
	if err != nil {
		return "", nil, err
	}
	if id.IsZero() {
		return "", nil, domain.ErrTaskRequired
	}
	return condition, args, nil
}

// readCondition is checkAttempt and within.
func readCondition(ctx context.Context, scope domain.Scope, attempt domain.Attempt, args ...any) (string, []any, error) {
	if err := checkAttempt(ctx, attempt); err != nil {
		return "", nil, err
	}
	return within(scope, args...)
}

// within returns the SQL condition that limits a statement to scope, and args with the
// condition's own argument, if it has one, appended. It returns domain.ErrOwnerIDRequired if
// scope names no owner, so that a scope left unset never widens to every task.
func within(scope domain.Scope, args ...any) (string, []any, error) {
	switch s := scope.(type) {
	case domain.EveryOwner:
		return "TRUE", args, nil
	case domain.SingleOwner:
		if s.Owner().IsZero() {
			return "", nil, domain.ErrOwnerIDRequired
		}
		args = append(args, s.Owner().String())
		return fmt.Sprintf("owner_id = $%d", len(args)), args, nil
	default:
		return "", nil, domain.ErrOwnerIDRequired
	}
}

// checkAttempt rejects a call before it touches storage.
func checkAttempt(ctx context.Context, attempt domain.Attempt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if attempt.IsZero() {
		return domain.ErrAttemptRequired
	}
	return nil
}

// checkWrite is checkAttempt for a write that is given its task.
func checkWrite(ctx context.Context, task *domain.Task, attempt domain.Attempt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if task == nil || task.ID().IsZero() {
		return domain.ErrTaskRequired
	}
	return checkAttempt(ctx, attempt)
}

func requireOneRow(tag pgconn.CommandTag) error {
	if tag.RowsAffected() == 0 {
		return domain.ErrTaskNotFound
	}
	return nil
}

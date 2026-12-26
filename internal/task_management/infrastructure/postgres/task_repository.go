// Package postgres holds the task-management context's PostgreSQL repository and its migrations.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const uniqueViolation = "23505"

var _ domain.TaskRepository = (*TaskRepository)(nil)

// TaskRepository is a domain.TaskRepository backed by Postgres. It is safe for concurrent use.
// Tasks it takes and returns are copies, so changing one does not change the stored task
// until it is passed to Save.
type TaskRepository struct{ db *sql.DB }

// NewTaskRepository returns a repository that uses db, whose Schema must already be migrated.
// The caller owns db and closes it.
func NewTaskRepository(db *sql.DB) *TaskRepository { return &TaskRepository{db: db} }

// Add stores task. It returns domain.ErrTaskRequired if task is nil or has no id, and
// domain.ErrDuplicateTask if a task with that id is already stored.
func (r *TaskRepository) Add(ctx context.Context, task *domain.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if task == nil || task.ID().IsZero() {
		return domain.ErrTaskRequired
	}

	_, err := r.db.ExecContext(ctx,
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

// Save replaces the stored task that has the same id and owner, last write wins. It returns
// domain.ErrTaskRequired if task is nil or has no id, and domain.ErrTaskNotFound if there is
// no such stored task, so a deleted task is never recreated.
func (r *TaskRepository) Save(ctx context.Context, task *domain.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if task == nil || task.ID().IsZero() {
		return domain.ErrTaskRequired
	}

	res, err := r.db.ExecContext(ctx,
		"UPDATE "+Schema+".tasks SET title = $3, status = $4, created_at = $5, updated_at = $6 WHERE id = $1 AND owner_id = $2",
		task.ID().String(), task.OwnerID().String(), task.Title().String(), task.Status().String(),
		task.CreatedAt(), task.UpdatedAt())
	if err != nil {
		return fmt.Errorf("saving task %s: %w", task.ID(), err)
	}
	return requireOneRow(res, task.ID())
}

// Delete removes the owner's task with the given id. It returns domain.ErrOwnerIDRequired if
// owner is the zero value and domain.ErrTaskNotFound if there is no such task.
func (r *TaskRepository) Delete(ctx context.Context, owner domain.OwnerID, id domain.TaskID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if owner.IsZero() {
		return domain.ErrOwnerIDRequired
	}

	res, err := r.db.ExecContext(ctx,
		"DELETE FROM "+Schema+".tasks WHERE id = $1 AND owner_id = $2", id.String(), owner.String())
	if err != nil {
		return fmt.Errorf("deleting task %s: %w", id, err)
	}
	return requireOneRow(res, id)
}

// GetByID returns the owner's task with the given id. It returns domain.ErrOwnerIDRequired if
// owner is the zero value and domain.ErrTaskNotFound if there is no such task.
func (r *TaskRepository) GetByID(ctx context.Context, owner domain.OwnerID, id domain.TaskID) (*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if owner.IsZero() {
		return nil, domain.ErrOwnerIDRequired
	}

	row := r.db.QueryRowContext(ctx,
		"SELECT "+columns+" FROM "+Schema+".tasks WHERE id = $1 AND owner_id = $2", id.String(), owner.String())
	task, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting task %s: %w", id, err)
	}
	return task, nil
}

// List returns the owner's tasks in the order they were added, or an empty slice if there are
// none. It returns domain.ErrOwnerIDRequired if owner is the zero value.
func (r *TaskRepository) List(ctx context.Context, owner domain.OwnerID) ([]*domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if owner.IsZero() {
		return nil, domain.ErrOwnerIDRequired
	}

	rows, err := r.db.QueryContext(ctx,
		"SELECT "+columns+" FROM "+Schema+".tasks WHERE owner_id = $1 ORDER BY seq", owner.String())
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err below reports any failure that matters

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

func requireOneRow(res sql.Result, id domain.TaskID) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting rows changed for task %s: %w", id, err)
	}
	if n == 0 {
		return domain.ErrTaskNotFound
	}
	return nil
}

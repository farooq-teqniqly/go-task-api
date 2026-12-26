package postgres

import (
	"fmt"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const columns = "id, title, status, owner_id, created_at, updated_at"

type scanner interface{ Scan(dest ...any) error }

// scanTask reads one row selected with columns and rebuilds the task, so a row that breaks a
// domain invariant is reported rather than returned.
func scanTask(s scanner) (*domain.Task, error) {
	var id, title, status, owner string
	var createdAt, updatedAt time.Time
	if err := s.Scan(&id, &title, &status, &owner, &createdAt, &updatedAt); err != nil {
		return nil, err
	}

	stored, err := parseRow(id, title, status, owner)
	if err != nil {
		return nil, fmt.Errorf("stored task %s is invalid: %w", id, err)
	}
	stored.CreatedAt, stored.UpdatedAt = createdAt.UTC(), updatedAt.UTC()

	task, err := domain.RestoreTask(stored)
	if err != nil {
		return nil, fmt.Errorf("stored task %s is invalid: %w", id, err)
	}
	return task, nil
}

func parseRow(id, title, status, owner string) (domain.StoredTask, error) {
	var s domain.StoredTask
	var err error
	if s.ID, err = domain.ParseTaskID(id); err != nil {
		return s, err
	}
	if s.Title, err = domain.NewTitle(title); err != nil {
		return s, err
	}
	if s.Status, err = domain.ParseStatus(status); err != nil {
		return s, err
	}
	s.OwnerID, err = domain.ParseOwnerID(owner)
	return s, err
}

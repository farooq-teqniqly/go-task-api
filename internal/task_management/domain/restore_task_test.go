package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func validStoredTask(t *testing.T) domain.StoredTask {
	t.Helper()
	return domain.StoredTask{
		ID:        domain.NewTaskID(),
		Title:     mustTitle(t, "Buy milk"),
		Status:    domain.Done,
		OwnerID:   mustOwnerID(t, "USER-7K2QXM9PZT"),
		CreatedAt: createdAt,
		UpdatedAt: completedAt,
	}
}

func TestRestoreTask_ValidValues_RebuildsTask(t *testing.T) {
	t.Parallel()
	stored := validStoredTask(t)

	task, err := domain.RestoreTask(stored)

	if err != nil {
		t.Fatalf("RestoreTask returned error %v", err)
	}
	if task.ID() != stored.ID || task.Title() != stored.Title || task.Status() != stored.Status ||
		task.OwnerID() != stored.OwnerID || !task.CreatedAt().Equal(createdAt) || !task.UpdatedAt().Equal(completedAt) {
		t.Errorf("restored task does not match stored values %+v", stored)
	}
}

func TestRestoreTask_InvalidValue_ReturnsError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*domain.StoredTask)
		want   error
	}{
		{name: "zero id", change: func(s *domain.StoredTask) { s.ID = domain.TaskID{} }, want: domain.ErrTaskIDRequired},
		{name: "zero title", change: func(s *domain.StoredTask) { s.Title = domain.Title{} }, want: domain.ErrTitleRequired},
		{name: "zero owner", change: func(s *domain.StoredTask) { s.OwnerID = domain.OwnerID{} }, want: domain.ErrOwnerIDRequired},
		{name: "unknown status", change: func(s *domain.StoredTask) { s.Status = domain.Status(7) }, want: domain.ErrUnknownStatus},
		{name: "zero creation time", change: func(s *domain.StoredTask) { s.CreatedAt = time.Time{} }, want: domain.ErrCreatedAtRequired},
		{name: "zero update time", change: func(s *domain.StoredTask) { s.UpdatedAt = time.Time{} }, want: domain.ErrUpdatedAtRequired},
		{name: "update before creation", change: func(s *domain.StoredTask) { s.UpdatedAt = createdAt.Add(-time.Second) }, want: domain.ErrUpdatedAtBeforeCreatedAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stored := validStoredTask(t)
			tc.change(&stored)

			task, err := domain.RestoreTask(stored)

			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if task != nil {
				t.Errorf("task = %v, want nil", task)
			}
		})
	}
}

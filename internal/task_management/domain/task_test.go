package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

var (
	createdAt   = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	completedAt = createdAt.Add(time.Hour)
	reopenedAt  = completedAt.Add(time.Hour)
)

func mustTitle(t *testing.T, s string) domain.Title {
	t.Helper()
	title, err := domain.NewTitle(s)
	if err != nil {
		t.Fatalf("NewTitle(%q) returned error %v", s, err)
	}
	return title
}

func mustOwnerID(t *testing.T, s string) domain.OwnerID {
	t.Helper()
	id, err := domain.ParseOwnerID(s)
	if err != nil {
		t.Fatalf("ParseOwnerID(%q) returned error %v", s, err)
	}
	return id
}

func newOpenTask(t *testing.T) *domain.Task {
	t.Helper()
	task, err := domain.NewTask(mustTitle(t, "Buy milk"), mustOwnerID(t, "USER-7K2QXM9PZT"), createdAt)
	if err != nil {
		t.Fatalf("NewTask returned error %v", err)
	}
	return task
}

func newDoneTask(t *testing.T) *domain.Task {
	t.Helper()
	task := newOpenTask(t)
	task.Complete(completedAt)
	return task
}

func TestNewTask_ZeroValueArgument_ReturnsError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		title   domain.Title
		owner   domain.OwnerID
		wantErr error
	}{
		{name: "zero title", title: domain.Title{}, owner: mustOwnerID(t, "USER-7K2QXM9PZT"), wantErr: domain.ErrTitleRequired},
		{name: "zero owner", title: mustTitle(t, "Buy milk"), owner: domain.OwnerID{}, wantErr: domain.ErrOwnerIDRequired},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			task, err := domain.NewTask(tc.title, tc.owner, createdAt)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("NewTask error = %v, want %v", err, tc.wantErr)
			}
			if task != nil {
				t.Fatalf("NewTask returned a task alongside error %v", err)
			}
		})
	}
}

func TestNewTask_ValidInput_ReturnsOpenTaskWithGivenValues(t *testing.T) {
	t.Parallel()
	title := mustTitle(t, "Buy milk")
	owner := mustOwnerID(t, "USER-7K2QXM9PZT")

	task, err := domain.NewTask(title, owner, createdAt)

	if err != nil {
		t.Fatalf("NewTask returned error %v", err)
	}
	if task.ID().IsZero() {
		t.Error("ID() is zero, want a generated id")
	}
	if task.Title() != title {
		t.Errorf("Title() = %v, want %v", task.Title(), title)
	}
	if task.OwnerID() != owner {
		t.Errorf("OwnerID() = %v, want %v", task.OwnerID(), owner)
	}
	if task.Status() != domain.Open {
		t.Errorf("Status() = %v, want Open", task.Status())
	}
	if !task.CreatedAt().Equal(createdAt) || !task.UpdatedAt().Equal(createdAt) {
		t.Errorf("CreatedAt() = %v, UpdatedAt() = %v, want both %v", task.CreatedAt(), task.UpdatedAt(), createdAt)
	}
}

func TestTask_Complete_TransitionsToDone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		newTask       func(*testing.T) *domain.Task
		wantUpdatedAt time.Time
	}{
		{name: "open task is completed", newTask: newOpenTask, wantUpdatedAt: reopenedAt},
		{name: "done task is unchanged", newTask: newDoneTask, wantUpdatedAt: completedAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := tc.newTask(t)

			task.Complete(reopenedAt)

			if task.Status() != domain.Done {
				t.Errorf("Status() = %v, want Done", task.Status())
			}
			if !task.UpdatedAt().Equal(tc.wantUpdatedAt) {
				t.Errorf("UpdatedAt() = %v, want %v", task.UpdatedAt(), tc.wantUpdatedAt)
			}
		})
	}
}

func TestTask_Reopen_TransitionsToOpen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		newTask       func(*testing.T) *domain.Task
		wantUpdatedAt time.Time
	}{
		{name: "done task is reopened", newTask: newDoneTask, wantUpdatedAt: reopenedAt},
		{name: "open task is unchanged", newTask: newOpenTask, wantUpdatedAt: createdAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := tc.newTask(t)

			task.Reopen(reopenedAt)

			if task.Status() != domain.Open {
				t.Errorf("Status() = %v, want Open", task.Status())
			}
			if !task.UpdatedAt().Equal(tc.wantUpdatedAt) {
				t.Errorf("UpdatedAt() = %v, want %v", task.UpdatedAt(), tc.wantUpdatedAt)
			}
		})
	}
}

func TestTask_Equals_ComparesByID(t *testing.T) {
	t.Parallel()
	task := newOpenTask(t)

	tests := []struct {
		name  string
		other *domain.Task
		want  bool
	}{
		{name: "same task", other: task, want: true},
		{name: "different task with same values", other: newOpenTask(t), want: false},
		{name: "nil", other: nil, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := task.Equals(tc.other)

			if got != tc.want {
				t.Fatalf("Equals() = %v, want %v", got, tc.want)
			}
		})
	}
}

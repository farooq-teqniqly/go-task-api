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
	laterAt     = reopenedAt.Add(time.Hour)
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
		now     time.Time
		wantErr error
	}{
		{name: "zero title", title: domain.Title{}, owner: mustOwnerID(t, "USER-7K2QXM9PZT"), now: createdAt, wantErr: domain.ErrTitleRequired},
		{name: "zero owner", title: mustTitle(t, "Buy milk"), owner: domain.OwnerID{}, now: createdAt, wantErr: domain.ErrOwnerIDRequired},
		{name: "zero time", title: mustTitle(t, "Buy milk"), owner: mustOwnerID(t, "USER-7K2QXM9PZT"), now: time.Time{}, wantErr: domain.ErrCreatedAtRequired},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			task, err := domain.NewTask(tc.title, tc.owner, tc.now)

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
		{name: "open task is completed", newTask: newOpenTask, wantUpdatedAt: laterAt},
		{name: "done task is unchanged", newTask: newDoneTask, wantUpdatedAt: completedAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := tc.newTask(t)

			task.Complete(laterAt)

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
		{name: "done task is reopened", newTask: newDoneTask, wantUpdatedAt: laterAt},
		{name: "open task is unchanged", newTask: newOpenTask, wantUpdatedAt: createdAt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := tc.newTask(t)

			task.Reopen(laterAt)

			if task.Status() != domain.Open {
				t.Errorf("Status() = %v, want Open", task.Status())
			}
			if !task.UpdatedAt().Equal(tc.wantUpdatedAt) {
				t.Errorf("UpdatedAt() = %v, want %v", task.UpdatedAt(), tc.wantUpdatedAt)
			}
		})
	}
}

func TestTask_StatusChangeBeforeLastUpdate_ClampsToLastUpdate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		newTask    func(*testing.T) *domain.Task
		change     func(*domain.Task, time.Time)
		at         time.Time
		wantStatus domain.Status
	}{
		{name: "complete at zero time", newTask: newOpenTask, change: (*domain.Task).Complete, at: time.Time{}, wantStatus: domain.Done},
		{name: "complete before creation", newTask: newOpenTask, change: (*domain.Task).Complete, at: createdAt.Add(-time.Minute), wantStatus: domain.Done},
		{name: "reopen at zero time", newTask: newDoneTask, change: (*domain.Task).Reopen, at: time.Time{}, wantStatus: domain.Open},
		{name: "reopen before completion", newTask: newDoneTask, change: (*domain.Task).Reopen, at: createdAt, wantStatus: domain.Open},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := tc.newTask(t)
			before := task.UpdatedAt()

			tc.change(task, tc.at)

			if task.Status() != tc.wantStatus {
				t.Errorf("Status() = %v, want %v", task.Status(), tc.wantStatus)
			}
			if !task.UpdatedAt().Equal(before) {
				t.Errorf("UpdatedAt() = %v, want %v", task.UpdatedAt(), before)
			}
		})
	}
}

func TestTask_NoOpStatusChange_LeavesUpdatedAtUnchanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		newTask func(*testing.T) *domain.Task
		change  func(*domain.Task, time.Time)
		at      time.Time
	}{
		{name: "complete a done task with a later time", newTask: newDoneTask, change: (*domain.Task).Complete, at: laterAt},
		{name: "complete a done task with the zero time", newTask: newDoneTask, change: (*domain.Task).Complete, at: time.Time{}},
		{name: "reopen an open task with a later time", newTask: newOpenTask, change: (*domain.Task).Reopen, at: laterAt},
		{name: "reopen an open task with the zero time", newTask: newOpenTask, change: (*domain.Task).Reopen, at: time.Time{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := tc.newTask(t)
			wantStatus, wantUpdatedAt := task.Status(), task.UpdatedAt()

			tc.change(task, tc.at)

			if task.Status() != wantStatus || !task.UpdatedAt().Equal(wantUpdatedAt) {
				t.Errorf("task = (%v, %v), want (%v, %v)", task.Status(), task.UpdatedAt(), wantStatus, wantUpdatedAt)
			}
		})
	}
}

func TestStatus_String_ReturnsName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status domain.Status
		want   string
	}{
		{status: domain.Open, want: "open"},
		{status: domain.Done, want: "done"},
		{status: domain.Status(99), want: "Status(99)"},
	}

	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()

			got := tc.status.String()

			if got != tc.want {
				t.Fatalf("String() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseStatus_KnownName_ReturnsStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input string
		want  domain.Status
	}{
		{input: "open", want: domain.Open},
		{input: "done", want: domain.Done},
		{input: "Open", want: domain.Open},
		{input: "DONE", want: domain.Done},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()

			got, err := domain.ParseStatus(tc.input)

			if err != nil {
				t.Fatalf("ParseStatus(%q) returned error %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseStatus(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseStatus_UnknownName_ReturnsErrUnknownStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "other word", input: "closed"},
		{name: "surrounding whitespace", input: " done "},
		{name: "formatted unknown status", input: "Status(99)"},
		{name: "numeric value", input: "1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.ParseStatus(tc.input)

			if !errors.Is(err, domain.ErrUnknownStatus) {
				t.Fatalf("ParseStatus(%q) error = %v, want %v", tc.input, err, domain.ErrUnknownStatus)
			}
		})
	}
}

func TestTask_Equals_ComparesByID(t *testing.T) {
	t.Parallel()
	task := newOpenTask(t)
	unconstructed := &domain.Task{}
	changedCopy := *task
	changedCopy.Complete(completedAt)

	tests := []struct {
		name  string
		task  *domain.Task
		other *domain.Task
		want  bool
	}{
		{name: "same task", task: task, other: task, want: true},
		{name: "separate copy with changed state", task: task, other: &changedCopy, want: true},
		{name: "different task with same values", task: task, other: newOpenTask(t), want: false},
		{name: "nil other", task: task, other: nil, want: false},
		{name: "nil receiver", task: nil, other: task, want: false},
		{name: "unconstructed tasks", task: unconstructed, other: &domain.Task{}, want: false},
		{name: "unconstructed task with itself", task: unconstructed, other: unconstructed, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := tc.task.Equals(tc.other)

			if got != tc.want {
				t.Fatalf("Equals() = %v, want %v", got, tc.want)
			}
		})
	}
}

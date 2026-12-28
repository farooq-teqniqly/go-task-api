package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestNewAttempt_Arguments_ReturnsAttemptOrError(t *testing.T) {
	t.Parallel()
	role, err := domain.ParseRole("subscriber")
	if err != nil {
		t.Fatalf("ParseRole: %v", err)
	}
	caller, err := domain.NewCaller(mustOwner(t, "USER-7K2QXM9PZT"), mustEmail(t, "ada@example.com"), role)
	if err != nil {
		t.Fatalf("NewCaller: %v", err)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	tests := []struct {
		name    string
		by      domain.Caller
		action  domain.Action
		at      time.Time
		wantErr error
	}{
		{"all given", caller, domain.DeleteAction, at, nil},
		{"zero caller", domain.Caller{}, domain.DeleteAction, at, domain.ErrCallerRequired},
		{"zero action", caller, 0, at, domain.ErrUnknownAction},
		{"unknown action", caller, domain.ListAction + 1, at, domain.ErrUnknownAction},
		{"zero time", caller, domain.DeleteAction, time.Time{}, domain.ErrAttemptTimeRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			attempt, err := domain.NewAttempt(tt.by, tt.action, tt.at)

			if !errors.Is(err, tt.wantErr) || attempt.IsZero() != (tt.wantErr != nil) {
				t.Fatalf("NewAttempt() = %v, %v; want error %v", attempt, err, tt.wantErr)
			}
			if tt.wantErr == nil && (attempt.By() != tt.by || attempt.Action() != tt.action ||
				!attempt.At().Equal(tt.at.Truncate(time.Microsecond))) {
				t.Errorf("NewAttempt() = %v", attempt)
			}
		})
	}
}

func TestAction_String_Value_ReturnsName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		action domain.Action
		want   string
	}{
		{domain.CreateAction, "create"},
		{domain.CompleteAction, "complete"},
		{domain.ReopenAction, "reopen"},
		{domain.DeleteAction, "delete"},
		{domain.GetAction, "get"},
		{domain.ListAction, "list"},
		{0, "Action(0)"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			if got := tt.action.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAuditError_Wrapped_KeepsTheCauseAndNamesTheAttempt(t *testing.T) {
	t.Parallel()
	cause := errors.New("disk full")
	id := domain.NewTaskID()

	var err error = &domain.AuditError{Action: domain.DeleteAction, TaskID: id, Err: cause}

	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(%v, cause) = false, want true", err)
	}
	if want := "auditing delete of task " + id.String() + ": disk full"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err, want)
	}
}

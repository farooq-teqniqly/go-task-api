package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestNewEmail_Value_ReturnsEmailOrError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, value string
		wantErr     error
	}{
		{"address", "ada@example.com", nil},
		{"empty", "", domain.ErrEmailRequired},
		{"blank", "  ", domain.ErrEmailRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			email, err := domain.NewEmail(tt.value)

			if !errors.Is(err, tt.wantErr) || email.IsZero() != (tt.wantErr != nil) {
				t.Errorf("NewEmail(%q) = %q, %v; want error %v", tt.value, email, err, tt.wantErr)
			}
		})
	}
}

func mustEmail(t *testing.T, s string) domain.Email {
	t.Helper()
	email, err := domain.NewEmail(s)
	if err != nil {
		t.Fatalf("NewEmail(%q): %v", s, err)
	}
	return email
}

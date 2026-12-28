package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestParseRole_Name_ReturnsRoleOrError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		wantErr error
	}{
		{"administrator", nil},
		{"subscriber", nil},
		{"Administrator", domain.ErrInvalidRole},
		{"", domain.ErrInvalidRole},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			role, err := domain.ParseRole(tt.name)

			if !errors.Is(err, tt.wantErr) || role.IsZero() != (tt.wantErr != nil) {
				t.Errorf("ParseRole(%q) = %q, %v; want error %v", tt.name, role, err, tt.wantErr)
			}
		})
	}
}

func TestNewCaller_Arguments_ReturnsCallerOrError(t *testing.T) {
	t.Parallel()
	id, err := domain.ParseOwnerID("USER-7K2QXM9PZT")
	if err != nil {
		t.Fatalf("ParseOwnerID: %v", err)
	}
	role, err := domain.ParseRole("subscriber")
	if err != nil {
		t.Fatalf("ParseRole: %v", err)
	}
	tests := []struct {
		name    string
		id      domain.OwnerID
		role    domain.Role
		wantErr error
	}{
		{"both given", id, role, nil},
		{"zero id", domain.OwnerID{}, role, domain.ErrOwnerIDRequired},
		{"zero role", id, domain.Role{}, domain.ErrRoleRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			caller, err := domain.NewCaller(tt.id, tt.role)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewCaller() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (caller.ID() != tt.id || caller.Role() != tt.role) {
				t.Errorf("NewCaller() = %v", caller)
			}
		})
	}
}

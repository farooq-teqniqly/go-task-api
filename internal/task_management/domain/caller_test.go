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
	email := mustEmail(t, "ada@example.com")
	tests := []struct {
		name    string
		id      domain.OwnerID
		email   domain.Email
		role    domain.Role
		wantErr error
	}{
		{"all given", id, email, role, nil},
		{"zero id", domain.OwnerID{}, email, role, domain.ErrOwnerIDRequired},
		{"zero email", id, domain.Email{}, role, domain.ErrEmailRequired},
		{"zero role", id, email, domain.Role{}, domain.ErrRoleRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			caller, err := domain.NewCaller(tt.id, tt.email, tt.role)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewCaller() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (caller.ID() != tt.id || caller.Email() != tt.email || caller.Role() != tt.role) {
				t.Errorf("NewCaller() = %v", caller)
			}
		})
	}
}

func TestCaller_Scope_ByRole_ReturnsWhatTheCallerMayActOn(t *testing.T) {
	t.Parallel()
	self, other := mustOwner(t, "USER-7K2QXM9PZT"), mustOwner(t, "USER-3F8WGH5NCD")
	tests := []struct {
		role       string
		wantScope  domain.Scope
		namesOther bool
	}{
		{"subscriber", domain.OwnedBy(self), false},
		{"administrator", domain.EveryOwner{}, true},
	}

	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			t.Parallel()
			role, err := domain.ParseRole(tt.role)
			if err != nil {
				t.Fatalf("ParseRole: %v", err)
			}
			caller, err := domain.NewCaller(self, mustEmail(t, "ada@example.com"), role)
			if err != nil {
				t.Fatalf("NewCaller: %v", err)
			}

			scope := caller.Scope()
			own, ownOK := caller.ScopeTo(self)
			others, otherOK := caller.ScopeTo(other)

			if scope != tt.wantScope {
				t.Errorf("Scope() = %#v, want %#v", scope, tt.wantScope)
			}
			if !ownOK || own != domain.OwnedBy(self) {
				t.Errorf("ScopeTo(self) = %#v, %t; want own scope", own, ownOK)
			}
			if otherOK != tt.namesOther || (otherOK && others != domain.OwnedBy(other)) {
				t.Errorf("ScopeTo(other) = %#v, %t; want allowed %t", others, otherOK, tt.namesOther)
			}
		})
	}
}

func mustOwner(t *testing.T, s string) domain.OwnerID {
	t.Helper()
	id, err := domain.ParseOwnerID(s)
	if err != nil {
		t.Fatalf("ParseOwnerID(%q): %v", s, err)
	}
	return id
}

package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

func TestSelectRole_RoleNames_ReturnsTheOnlyRole(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		names   []string
		want    string
		wantErr error
	}{
		"administrator":            {names: []string{"administrator"}, want: "administrator"},
		"subscriber":               {names: []string{"subscriber"}, want: "subscriber"},
		"other names are ignored":  {names: []string{"offline_access", "subscriber"}, want: "subscriber"},
		"a repeated role is one":   {names: []string{"subscriber", "subscriber"}, want: "subscriber"},
		"neither":                  {names: []string{"offline_access"}, wantErr: domain.ErrNotExactlyOneRole},
		"none at all":              {wantErr: domain.ErrNotExactlyOneRole},
		"both":                     {names: []string{"administrator", "subscriber"}, wantErr: domain.ErrNotExactlyOneRole},
		"names are case sensitive": {names: []string{"Administrator"}, wantErr: domain.ErrNotExactlyOneRole},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.SelectRole(tt.names)

			if !errors.Is(err, tt.wantErr) || got.String() != tt.want {
				t.Errorf("SelectRole(%q) = %q, %v; want %q, %v", tt.names, got, err, tt.want, tt.wantErr)
			}
			if got.IsZero() != (tt.wantErr != nil) {
				t.Errorf("IsZero() = %t", got.IsZero())
			}
		})
	}
}

func TestRole_IsAdministrator_Role_ReportsWhetherItIs(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{"administrator": true, "subscriber": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			role, err := domain.SelectRole([]string{name})
			if err != nil {
				t.Fatalf("SelectRole: %v", err)
			}

			got := role.IsAdministrator()

			if got != want {
				t.Errorf("IsAdministrator() = %t, want %t", got, want)
			}
		})
	}
}

package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

func TestNewIdentity_Input_ReturnsIdentityOrError(t *testing.T) {
	t.Parallel()

	const issuer = "https://id.example/realms/go-task-api"
	tests := []struct {
		name            string
		issuer, subject string
		wantErr         error
	}{
		{name: "issuer and subject", issuer: issuer, subject: "abc"},
		{name: "blank issuer", issuer: " ", subject: "abc", wantErr: domain.ErrInvalidIdentity},
		{name: "blank subject", issuer: issuer, subject: "", wantErr: domain.ErrInvalidIdentity},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewIdentity(tc.issuer, tc.subject)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if !got.IsZero() {
					t.Errorf("identity = %v, want the zero value", got)
				}
				return
			}
			if got.Issuer() != tc.issuer || got.Subject() != tc.subject {
				t.Errorf("identity = (%q, %q), want (%q, %q)", got.Issuer(), got.Subject(), tc.issuer, tc.subject)
			}
		})
	}
}

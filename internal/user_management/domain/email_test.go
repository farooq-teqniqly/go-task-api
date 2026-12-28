package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

func TestNewEmail_Input_ReturnsEmailOrError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "address", input: "ada@example.com", want: "ada@example.com"},
		{name: "empty", input: "", wantErr: domain.ErrInvalidEmail},
		{name: "blank", input: "  ", wantErr: domain.ErrInvalidEmail},
		{name: "plus tag and subdomain", input: "ada+tasks@mail.example.com", want: "ada+tasks@mail.example.com"},
		{name: "no at sign", input: "ada.example.com", wantErr: domain.ErrInvalidEmail},
		{name: "no local part", input: "@example.com", wantErr: domain.ErrInvalidEmail},
		{name: "no domain", input: "ada@", wantErr: domain.ErrInvalidEmail},
		{name: "two at signs", input: "ada@@example.com", wantErr: domain.ErrInvalidEmail},
		{name: "space inside", input: "ada lovelace@example.com", wantErr: domain.ErrInvalidEmail},
		{name: "surrounding space", input: " ada@example.com ", wantErr: domain.ErrInvalidEmail},
		{name: "display name", input: "Ada <ada@example.com>", wantErr: domain.ErrInvalidEmail},
		{name: "angle brackets", input: "<ada@example.com>", wantErr: domain.ErrInvalidEmail},
		{name: "two addresses", input: "ada@example.com, bob@example.com", wantErr: domain.ErrInvalidEmail},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewEmail(tc.input)

			if !errors.Is(err, tc.wantErr) || got.String() != tc.want || got.IsZero() != (tc.want == "") {
				t.Errorf("NewEmail(%q) = (%q, %v), want (%q, %v)", tc.input, got, err, tc.want, tc.wantErr)
			}
		})
	}
}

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

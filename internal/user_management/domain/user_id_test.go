package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

func TestNewUserID_Called_ReturnsDistinctParseableIDs(t *testing.T) {
	t.Parallel()

	first, second := domain.NewUserID(), domain.NewUserID()

	if first.IsZero() || first == second {
		t.Fatalf("NewUserID() = %q then %q, want two distinct non-zero ids", first, second)
	}
	if got, err := domain.ParseUserID(first.String()); err != nil || got != first {
		t.Errorf("ParseUserID(%q) = (%q, %v), want the same id", first, got, err)
	}
}

func TestParseUserID_Input_ReturnsCanonicalIDOrError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "canonical", input: "USER-7K2QXM9PZT", want: "USER-7K2QXM9PZT"},
		{name: "lowercase with substitutions", input: "user-ok2qxm9pzl", want: "USER-0K2QXM9PZ1"},
		{name: "empty", input: "", wantErr: domain.ErrInvalidUserID},
		{name: "wrong prefix", input: "TASK-7K2QXM9PZT", wantErr: domain.ErrInvalidUserID},
		{name: "too short", input: "USER-7K2QXM9PZ", wantErr: domain.ErrInvalidUserID},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.ParseUserID(tc.input)

			if !errors.Is(err, tc.wantErr) || got.String() != tc.want {
				t.Errorf("ParseUserID(%q) = (%q, %v), want (%q, %v)", tc.input, got, err, tc.want, tc.wantErr)
			}
		})
	}
}

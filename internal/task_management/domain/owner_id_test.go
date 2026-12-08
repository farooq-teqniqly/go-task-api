package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestParseOwnerID_InvalidInput_ReturnsErrInvalidOwnerID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "whitespace only", input: " \t "},
		{name: "not an id", input: "owner-1"},
		{name: "task id", input: "TASK-7K2QXM9PZT"},
		{name: "surrounding whitespace", input: " USER-7K2QXM9PZT "},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.ParseOwnerID(tc.input)

			if !errors.Is(err, domain.ErrInvalidOwnerID) {
				t.Fatalf("ParseOwnerID(%q) error = %v, want %v", tc.input, err, domain.ErrInvalidOwnerID)
			}
		})
	}
}

func TestParseOwnerID_ValidInput_ReturnsCanonicalID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "canonical", input: "USER-7K2QXM9PZT", want: "USER-7K2QXM9PZT"},
		{name: "lowercase", input: "user-7k2qxm9pzt", want: "USER-7K2QXM9PZT"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			id, err := domain.ParseOwnerID(tc.input)

			if err != nil {
				t.Fatalf("ParseOwnerID(%q) returned error %v", tc.input, err)
			}
			if got := id.String(); got != tc.want {
				t.Fatalf("ParseOwnerID(%q).String() = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestOwnerID_IsZero_ReportsWhetherParsed(t *testing.T) {
	t.Parallel()

	var zero domain.OwnerID
	parsed, err := domain.ParseOwnerID("USER-7K2QXM9PZT")
	if err != nil {
		t.Fatalf("ParseOwnerID returned error %v", err)
	}

	if !zero.IsZero() {
		t.Error("zero OwnerID: IsZero() = false, want true")
	}
	if parsed.IsZero() {
		t.Error("parsed OwnerID: IsZero() = true, want false")
	}
}

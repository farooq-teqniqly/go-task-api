package domain_test

import (
	"errors"
	"regexp"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

var canonicalTaskID = regexp.MustCompile(`^TASK-[0-9A-HJKMNP-TV-Z]{10}$`)

func TestNewTaskID_Called_ReturnsTaskPrefixedID(t *testing.T) {
	t.Parallel()

	id := domain.NewTaskID()

	if !canonicalTaskID.MatchString(id.String()) {
		t.Fatalf("NewTaskID() = %q, want TASK- followed by 10 Crockford base32 characters", id)
	}
}

func TestNewTaskID_CalledTwice_ReturnsDistinctNonZeroIDs(t *testing.T) {
	t.Parallel()

	first := domain.NewTaskID()
	second := domain.NewTaskID()

	if first.IsZero() || second.IsZero() {
		t.Fatalf("NewTaskID returned a zero id: %v, %v", first, second)
	}
	if first == second {
		t.Fatalf("NewTaskID returned the same id twice: %v", first)
	}
}

func TestParseTaskID_StringOfNewTaskID_RoundTrips(t *testing.T) {
	t.Parallel()

	original := domain.NewTaskID()

	parsed, err := domain.ParseTaskID(original.String())

	if err != nil {
		t.Fatalf("ParseTaskID(%q) returned error %v", original.String(), err)
	}
	if parsed != original {
		t.Fatalf("ParseTaskID(%q) = %v, want %v", original.String(), parsed, original)
	}
}

func TestParseTaskID_NonCanonicalInput_EqualsCanonicalID(t *testing.T) {
	t.Parallel()

	canonical, err := domain.ParseTaskID("TASK-7K2QXM9PZT")
	if err != nil {
		t.Fatalf("ParseTaskID returned error %v", err)
	}

	lower, err := domain.ParseTaskID("task-7k2qxm9pzt")

	if err != nil {
		t.Fatalf("ParseTaskID returned error %v", err)
	}
	if lower != canonical {
		t.Fatalf("ParseTaskID(lowercase) = %v, want %v", lower, canonical)
	}
}

func TestParseTaskID_InvalidInput_ReturnsErrInvalidTaskID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "not an id", input: "task-1"},
		{name: "other prefix", input: "USER-7K2QXM9PZT"},
		{name: "uuid", input: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.ParseTaskID(tc.input)

			if !errors.Is(err, domain.ErrInvalidTaskID) {
				t.Fatalf("ParseTaskID(%q) error = %v, want %v", tc.input, err, domain.ErrInvalidTaskID)
			}
		})
	}
}

func TestTaskID_IsZero_ZeroValue_ReturnsTrue(t *testing.T) {
	t.Parallel()

	var zero domain.TaskID

	if !zero.IsZero() {
		t.Fatal("zero TaskID: IsZero() = false, want true")
	}
}

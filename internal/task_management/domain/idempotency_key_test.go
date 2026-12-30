package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestNewIdempotencyKey_Input_ReturnsKeyOrError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  error
	}{
		{"one character", "a", nil},
		{"uuid", "8e03978e-40d5-43e8-bc93-6894a57f9324", nil},
		{"space, quote and backslash", ` "\~`, nil},
		{"longest", strings.Repeat("a", 255), nil},
		{"empty", "", domain.ErrInvalidIdempotencyKey},
		{"too long", strings.Repeat("a", 256), domain.ErrInvalidIdempotencyKey},
		{"control character", "a\tb", domain.ErrInvalidIdempotencyKey},
		{"delete character", "a\x7f", domain.ErrInvalidIdempotencyKey},
		{"non-ascii", "café", domain.ErrInvalidIdempotencyKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			key, err := domain.NewIdempotencyKey(tt.input)

			if !errors.Is(err, tt.want) {
				t.Fatalf("NewIdempotencyKey(%q) error = %v, want %v", tt.input, err, tt.want)
			}
			if tt.want == nil && (key.String() != tt.input || key.IsZero()) {
				t.Errorf("key = %q (zero %t), want %q", key, key.IsZero(), tt.input)
			}
		})
	}
}

func TestNewRequestFingerprint_Requests_MatchOnlyWhenTitleAndOwnerDo(t *testing.T) {
	t.Parallel()
	owner, empty := domain.SentOwner("USER-7K2QXM9PZT"), domain.SentOwner("")
	base := domain.NewRequestFingerprint("a", nil)

	tests := []struct {
		name  string
		other domain.RequestFingerprint
		same  bool
	}{
		{"same request", domain.NewRequestFingerprint("a", nil), true},
		{"different title", domain.NewRequestFingerprint("b", nil), false},
		{"surrounding space in the title", domain.NewRequestFingerprint(" a", nil), false},
		{"owner named", domain.NewRequestFingerprint("a", &owner), false},
		{"empty owner named", domain.NewRequestFingerprint("a", &empty), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.other == base; got != tt.same {
				t.Errorf("equal = %t, want %t", got, tt.same)
			}
		})
	}
}

package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestNewTitle_InvalidInput_ReturnsError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "empty", input: "", wantErr: domain.ErrTitleRequired},
		{name: "whitespace only", input: " \t\n ", wantErr: domain.ErrTitleRequired},
		{name: "151 characters", input: strings.Repeat("a", 151), wantErr: domain.ErrTitleTooLong},
		{name: "151 multi-byte characters", input: strings.Repeat("é", 151), wantErr: domain.ErrTitleTooLong},
		{name: "invalid UTF-8", input: "Buy \xffmilk", wantErr: domain.ErrTitleInvalid},
		{name: "NUL character", input: "Buy\x00milk", wantErr: domain.ErrTitleInvalid},
		{name: "embedded newline", input: "Buy\nmilk", wantErr: domain.ErrTitleInvalid},
		{name: "embedded tab", input: "Buy\tmilk", wantErr: domain.ErrTitleInvalid},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.NewTitle(tc.input)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("NewTitle(%q) error = %v, want %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestNewTitle_ValidInput_ReturnsTrimmedTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "plain", input: "Buy milk", want: "Buy milk"},
		{name: "surrounding whitespace", input: "  Buy milk \t", want: "Buy milk"},
		{name: "150 characters", input: strings.Repeat("a", 150), want: strings.Repeat("a", 150)},
		{name: "150 multi-byte characters", input: strings.Repeat("é", 150), want: strings.Repeat("é", 150)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			title, err := domain.NewTitle(tc.input)

			if err != nil {
				t.Fatalf("NewTitle(%q) returned error %v", tc.input, err)
			}
			if got := title.String(); got != tc.want {
				t.Fatalf("NewTitle(%q).String() = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestTitle_IsZero_ReportsWhetherConstructed(t *testing.T) {
	t.Parallel()

	var zero domain.Title
	valid, err := domain.NewTitle("Buy milk")
	if err != nil {
		t.Fatalf("NewTitle returned error %v", err)
	}

	if !zero.IsZero() {
		t.Error("zero Title: IsZero() = false, want true")
	}
	if valid.IsZero() {
		t.Error("constructed Title: IsZero() = true, want false")
	}
}

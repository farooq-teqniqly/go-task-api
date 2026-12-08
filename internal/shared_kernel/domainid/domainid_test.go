package domainid_test

import (
	"errors"
	"regexp"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/domainid"
)

var canonicalTestID = regexp.MustCompile(`^TEST-[0-9A-HJKMNP-TV-Z]{10}$`)

func TestMustPrefix_InvalidPrefix_Panics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		prefix string
	}{
		{name: "empty", prefix: ""},
		{name: "three letters", prefix: "TAS"},
		{name: "five letters", prefix: "TASKS"},
		{name: "lowercase", prefix: "task"},
		{name: "digit", prefix: "TAS1"},
		{name: "non-ASCII letter", prefix: "TAŞK"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if recover() == nil {
					t.Fatalf("MustPrefix(%q) did not panic", tc.prefix)
				}
			}()

			domainid.MustPrefix(tc.prefix)
		})
	}
}

func TestNew_ValidPrefix_ReturnsPrefixedCrockfordBody(t *testing.T) {
	t.Parallel()
	prefix := domainid.MustPrefix("TEST")

	id := domainid.New(prefix)

	if !canonicalTestID.MatchString(id) {
		t.Fatalf("New() = %q, want TEST- followed by %d Crockford base32 characters", id, domainid.BodyLength)
	}
}

func TestNew_CalledRepeatedly_ReturnsDistinctIDs(t *testing.T) {
	t.Parallel()
	prefix := domainid.MustPrefix("TEST")
	seen := make(map[string]bool)

	for range 1000 {
		id := domainid.New(prefix)

		if seen[id] {
			t.Fatalf("New() returned duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestNew_ZeroPrefix_Panics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Fatal("New(Prefix{}) did not panic")
		}
	}()

	domainid.New(domainid.Prefix{})
}

func TestParse_ZeroPrefix_Panics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Fatal("Parse(..., Prefix{}) did not panic")
		}
	}()

	_, _ = domainid.Parse("TEST-7K2QXM9PZT", domainid.Prefix{})
}

func TestParse_ValidInput_ReturnsCanonicalID(t *testing.T) {
	t.Parallel()
	prefix := domainid.MustPrefix("TEST")

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "canonical", input: "TEST-7K2QXM9PZT", want: "TEST-7K2QXM9PZT"},
		{name: "lowercase", input: "test-7k2qxm9pzt", want: "TEST-7K2QXM9PZT"},
		{name: "letter O read as zero", input: "TEST-O0oABCDEFG", want: "TEST-000ABCDEFG"},
		{name: "letters I and L read as one", input: "TEST-IiLl1ABCDE", want: "TEST-11111ABCDE"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := domainid.Parse(tc.input, prefix)

			if err != nil {
				t.Fatalf("Parse(%q) returned error %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("Parse(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestParse_InvalidInput_ReturnsErrInvalidID(t *testing.T) {
	t.Parallel()
	prefix := domainid.MustPrefix("TEST")

	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "prefix only", input: "TEST-"},
		{name: "wrong prefix", input: "USER-7K2QXM9PZT"},
		{name: "missing dash", input: "TEST7K2QXM9PZT"},
		{name: "body too short", input: "TEST-7K2QXM9PZ"},
		{name: "body too long", input: "TEST-7K2QXM9PZTA"},
		{name: "letter U", input: "TEST-7K2QXM9PZU"},
		{name: "punctuation", input: "TEST-7K2QXM9PZ!"},
		{name: "surrounding whitespace", input: " TEST-7K2QXM9PZT "},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domainid.Parse(tc.input, prefix)

			if !errors.Is(err, domainid.ErrInvalidID) {
				t.Fatalf("Parse(%q) error = %v, want %v", tc.input, err, domainid.ErrInvalidID)
			}
		})
	}
}

func TestParse_OutputOfNew_RoundTrips(t *testing.T) {
	t.Parallel()
	prefix := domainid.MustPrefix("TEST")
	id := domainid.New(prefix)

	got, err := domainid.Parse(id, prefix)

	if err != nil {
		t.Fatalf("Parse(%q) returned error %v", id, err)
	}
	if got != id {
		t.Fatalf("Parse(%q) = %q, want it unchanged", id, got)
	}
}

package archtest_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var postgresImageLine = regexp.MustCompile(`(?m)^\s*image:\s*(\S*postgres:\S+)\s*$`)

// This test file may import testsupport: the ban applies to production code only.
func TestPostgresImage_AcrossComposeKindAndTestSupport_IsOneTag(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")

	tests := []struct {
		name string
		path string
	}{
		{"compose file", "compose.yaml"},
		{"kind manifest", filepath.Join("deploy", "k8s", "base", "postgres.yaml")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(filepath.Join(root, tt.path))
			if err != nil {
				t.Fatalf("reading %s: %v", tt.path, err)
			}

			matches := postgresImageLine.FindAllSubmatch(data, -1)

			if len(matches) != 1 {
				t.Fatalf("%s: want exactly one postgres image line, found %d", tt.path, len(matches))
			}
			if got := string(matches[0][1]); got != testsupport.PostgresImage {
				t.Errorf("%s pins %q, but testsupport.PostgresImage is %q", tt.path, got, testsupport.PostgresImage)
			}
		})
	}
}

package archtest_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

// The image reference is matched wherever it appears, so a pin in a shell command (such as the
// release smoke test) is caught as well as an `image:` field.
var postgresImageRef = regexp.MustCompile(`docker\.io/library/postgres:[^\s\\'"]+`)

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

			refs := postgresImageRefs(t, filepath.Join(root, tt.path))

			if len(refs) != 1 {
				t.Fatalf("%s: want exactly one postgres image reference, found %d", tt.path, len(refs))
			}
			if refs[0] != testsupport.PostgresImage {
				t.Errorf("%s pins %q, but testsupport.PostgresImage is %q", tt.path, refs[0], testsupport.PostgresImage)
			}
		})
	}
}

func TestPostgresImage_InWorkflows_IsTheTestSupportTag(t *testing.T) {
	t.Parallel()
	workflows, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.y*ml"))
	if err != nil || len(workflows) == 0 {
		t.Fatalf("finding workflows: %v (found %d)", err, len(workflows))
	}

	for _, path := range workflows {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			refs := postgresImageRefs(t, path)

			for _, ref := range refs {
				if ref != testsupport.PostgresImage {
					t.Errorf("%s pins %q, but testsupport.PostgresImage is %q", path, ref, testsupport.PostgresImage)
				}
			}
		})
	}
}

func postgresImageRefs(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return postgresImageRef.FindAllString(string(data), -1)
}

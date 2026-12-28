package archtest_test

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

// A reference is matched wherever it appears, so a pin in a shell command (such as the release
// smoke test) is caught as well as an `image:` field. It may omit the Docker Hub prefix, and it
// may be a tag or a digest. A connection URL (postgres://...) is not an image.
var postgresImageRef = regexp.MustCompile(`(?:^|[\s'"=])((?:docker\.io/library/)?postgres[:@][^\s/\\'"][^\s\\'"]*)`)

const hubPrefix = "docker.io/library/"

func TestPostgresImageRefs_Text_FindsEveryImageReference(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want []string
	}{
		{"image field", "    image: docker.io/library/postgres:17.6-alpine\n", []string{"docker.io/library/postgres:17.6-alpine"}},
		{"shell argument with continuation", "  docker.io/library/postgres:17.6-alpine \\\n", []string{"docker.io/library/postgres:17.6-alpine"}},
		{"no hub prefix", "image: postgres:18-alpine\n", []string{"postgres:18-alpine"}},
		{"latest", "docker run postgres:latest\n", []string{"postgres:latest"}},
		{"digest", "image: postgres@sha256:abc123\n", []string{"postgres@sha256:abc123"}},
		{"connection url", "DATABASE_URL: postgres://u:p@db:5432/x\n", nil},
		{"unrelated text", "uses: actions/checkout\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := postgresImageRefs([]byte(tt.text))

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("postgresImageRefs(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func TestPostgresImage_AcrossComposeKindAndTestSupport_IsOneTag(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")

	tests := []struct {
		name string
		path string
	}{
		{"compose file", "compose.yaml"},
		{"kind manifest", filepath.Join("deploy", "k8s", "base", "postgres.yaml")},
		{"keycloak database init", filepath.Join("deploy", "keycloak", "keycloak.yaml")},
		{"release smoke test", filepath.Join(".github", "workflows", "release.yaml")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			refs := readImageRefs(t, filepath.Join(root, tt.path))

			if len(refs) != 1 {
				t.Fatalf("%s: want exactly one postgres image reference, found %d", tt.path, len(refs))
			}
			if refs[0] != normalize(testsupport.PostgresImage) {
				t.Errorf("%s pins %q, but testsupport.PostgresImage is %q", tt.path, refs[0], testsupport.PostgresImage)
			}
		})
	}
}

func TestPostgresImage_InAnyWorkflow_IsTheTestSupportTag(t *testing.T) {
	t.Parallel()
	workflows, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.y*ml"))
	if err != nil || len(workflows) == 0 {
		t.Fatalf("finding workflows: %v (found %d)", err, len(workflows))
	}

	for _, path := range workflows {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			refs := readImageRefs(t, path)

			for _, ref := range refs {
				if ref != normalize(testsupport.PostgresImage) {
					t.Errorf("%s pins %q, but testsupport.PostgresImage is %q", path, ref, testsupport.PostgresImage)
				}
			}
		})
	}
}

func readImageRefs(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	refs := postgresImageRefs(data)
	for i, ref := range refs {
		refs[i] = normalize(ref)
	}

	return refs
}

func postgresImageRefs(data []byte) []string {
	var refs []string
	for _, m := range postgresImageRef.FindAllStringSubmatch(string(data), -1) {
		refs = append(refs, m[1])
	}

	return refs
}

func normalize(ref string) string {
	return strings.TrimPrefix(ref, hubPrefix)
}

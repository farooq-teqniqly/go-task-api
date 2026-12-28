package archtest_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var keycloakImageRef = regexp.MustCompile(`quay\.io/keycloak/keycloak[:@][^\s'"]+`)

func TestKeycloakImage_AcrossComposeKindAndTestSupport_IsOneTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
	}{
		{"compose file", "compose.yaml"},
		{"kind manifest", filepath.Join("deploy", "keycloak", "keycloak.yaml")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(filepath.Join("..", "..", tt.path))
			if err != nil {
				t.Fatalf("reading %s: %v", tt.path, err)
			}

			got := keycloakImageRef.FindAllString(string(data), -1)

			if want := []string{testsupport.KeycloakImage}; !slices.Equal(got, want) {
				t.Errorf("%s pins %q, want %q", tt.path, got, want)
			}
		})
	}
}

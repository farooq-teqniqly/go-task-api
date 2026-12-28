package keycloaktest_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

var keycloak *testsupport.Keycloak

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()
	kc, err := testsupport.StartKeycloak(ctx, filepath.Join("..", "..", "deploy", "keycloak", "realms"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	keycloak = kc

	code := m.Run()

	if err := kc.Terminate(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "stopping keycloak:", err)
		return 1
	}

	return code
}

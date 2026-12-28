package testsupport

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// KeycloakImage is the pinned Keycloak image that compose, kind and tests run.
const KeycloakImage = "quay.io/keycloak/keycloak:26.8.4"

const (
	// KeycloakAdmin is the bootstrap administrator's username in a test Keycloak.
	KeycloakAdmin = "admin"
	keycloakPort  = "8080/tcp"
)

// Keycloak is one running Keycloak container with the repository's realms imported.
type Keycloak struct {
	// URL is the base address, for example http://localhost:32768.
	URL string
	// AdminPassword is the random password of KeycloakAdmin.
	AdminPassword string
	// ClientSecret is the random secret of every service account in the test realm.
	ClientSecret string
	stop         func(context.Context) error
}

// StartKeycloak starts a pinned Keycloak container that imports every realm file in realmDir
// and waits until it serves requests. It returns an error, never a skip, when no container
// runtime is reachable.
func StartKeycloak(ctx context.Context, realmDir string) (*Keycloak, error) {
	files, err := realmFiles(realmDir)
	if err != nil {
		return nil, err
	}

	admin, secret := randomPassword(), randomPassword()
	container, err := testcontainers.Run(ctx, KeycloakImage,
		testcontainers.WithCmd("start-dev", "--import-realm"),
		testcontainers.WithEnv(map[string]string{
			"KC_BOOTSTRAP_ADMIN_USERNAME": KeycloakAdmin,
			"KC_BOOTSTRAP_ADMIN_PASSWORD": admin,
			"GOOGLE_CLIENT_ID":            "test-google-client",
			"GOOGLE_CLIENT_SECRET":        randomPassword(),
			"TEST_CLIENT_SECRET":          secret,
		}),
		testcontainers.WithFiles(files...),
		testcontainers.WithExposedPorts(keycloakPort),
		testcontainers.WithWaitStrategy(
			wait.ForHTTP("/realms/go-task-api-test/.well-known/openid-configuration").
				WithPort(keycloakPort).WithStartupTimeout(startupTimeout)),
	)
	if err != nil {
		return nil, fmt.Errorf("starting %s (a Docker-compatible container runtime is required): %w%s",
			KeycloakImage, err, containerLogs(ctx, container))
	}

	endpoint, err := container.PortEndpoint(ctx, keycloakPort, "http")
	if err != nil {
		_ = container.Terminate(ctx) // best effort; the endpoint error is the one to report
		return nil, fmt.Errorf("reading keycloak endpoint: %w", err)
	}

	return &Keycloak{
		URL:           endpoint,
		AdminPassword: admin,
		ClientSecret:  secret,
		stop: func(ctx context.Context) error {
			return container.Terminate(ctx)
		},
	}, nil
}

// Terminate removes the container.
func (k *Keycloak) Terminate(ctx context.Context) error { return k.stop(ctx) }

func realmFiles(dir string) ([]testcontainers.ContainerFile, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*-realm.json"))
	if err != nil {
		return nil, fmt.Errorf("finding realm files in %s: %w", dir, err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no *-realm.json files in %s", dir)
	}

	files := make([]testcontainers.ContainerFile, 0, len(paths))
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", p, err)
		}
		files = append(files, testcontainers.ContainerFile{
			HostFilePath:      abs,
			ContainerFilePath: "/opt/keycloak/data/import/" + filepath.Base(p),
			FileMode:          0o644,
		})
	}

	return files, nil
}

// containerLogs returns the tail of a failed container's output, which names the realm import
// error that the wait strategy only reports as a timeout or an exit.
func containerLogs(ctx context.Context, c testcontainers.Container) string {
	// A failed Run returns a nil pointer, which is not a nil interface (unlike null in C#).
	if d, ok := c.(*testcontainers.DockerContainer); ok && d == nil {
		return ""
	}
	defer func() { _ = c.Terminate(ctx) }() // best effort; the start error is the one to report

	logs, err := c.Logs(ctx)
	if err != nil {
		return fmt.Sprintf(" (reading container logs: %v)", err)
	}
	out, err := io.ReadAll(logs)
	if err != nil {
		return fmt.Sprintf(" (reading container logs: %v)", err)
	}
	lines := strings.Split(string(out), "\n")
	fmt.Fprintln(os.Stderr, strings.Join(lines[max(0, len(lines)-40):], "\n"))

	return " (container log tail printed above)"
}

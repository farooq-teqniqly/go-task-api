// Package testsupport starts real infrastructure for tests. Production code must not import it;
// internal/archtest enforces that.
package testsupport

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// PostgresImage is the pinned Postgres image every test binary starts.
const PostgresImage = "docker.io/library/postgres:17.6-alpine"

const startupTimeout = 2 * time.Minute

// Postgres is one running Postgres container. It hands each test its own empty database.
type Postgres struct {
	base *url.URL
	stop func(context.Context) error
	db   *sql.DB
	next atomic.Int64
}

// StartPostgres starts a pinned Postgres container and waits until it accepts connections.
// It returns an error, never a skip, when no container runtime is reachable. The container's
// password is random and lives only as long as the container.
func StartPostgres(ctx context.Context) (*Postgres, error) {
	container, err := tcpostgres.Run(ctx, PostgresImage,
		tcpostgres.WithDatabase("postgres"),
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword(randomPassword()),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(startupTimeout)),
	)
	if err != nil {
		return nil, fmt.Errorf("starting %s (a Docker-compatible container runtime is required; "+
			"see docs/developer-onboarding.md#container-runtime-for-tests): %w", PostgresImage, err)
	}

	pg, err := connect(ctx, container)
	if err != nil {
		_ = container.Terminate(ctx) // best effort; the connection error is the one to report
		return nil, err
	}

	return pg, nil
}

func connect(ctx context.Context, container *tcpostgres.PostgresContainer) (*Postgres, error) {
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, fmt.Errorf("reading connection string: %w", err)
	}

	base, err := url.Parse(dsn)
	if err != nil {
		return nil, fmt.Errorf("parsing connection string: %w", err)
	}

	// sql.Open only validates the driver name; it opens no connection.
	db, _ := sql.Open("pgx", dsn)

	return &Postgres{
		base: base,
		db:   db,
		stop: func(ctx context.Context) error {
			return errors.Join(db.Close(), container.Terminate(ctx))
		},
	}, nil
}

// randomPassword returns 128 random bits in hex. crypto/rand.Read aborts the program rather than
// return an error, so there is none to handle.
func randomPassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

// Terminate closes the admin connection and removes the container.
func (p *Postgres) Terminate(ctx context.Context) error {
	return p.stop(ctx)
}

// NewDatabase creates an empty database for t, returns its connection string, and drops the
// database when t finishes.
func (p *Postgres) NewDatabase(t testing.TB) string {
	t.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("test_%d", p.next.Add(1))
	quoted := pgx.Identifier{name}.Sanitize()

	if _, err := p.db.ExecContext(ctx, "CREATE DATABASE "+quoted); err != nil { // NOSONAR: quoted is a pgx-sanitized identifier built from a counter; DDL cannot be parameterized
		t.Fatalf("creating database %s: %v", name, err)
	}
	t.Cleanup(func() {
		if _, err := p.db.ExecContext(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil { // NOSONAR: same sanitized identifier
			t.Errorf("dropping database %s: %v", name, err)
		}
	})

	u := *p.base
	u.Path = "/" + name

	return u.String()
}

// RunMain starts the shared container, passes it to set, runs the package's tests, and removes
// the container. A TestMain calls it and exits with the result. A missing container runtime
// fails the run with a message, and so does a container that cannot be removed; the tests are
// never skipped.
func RunMain(m *testing.M, set func(*Postgres)) int {
	return runMain(context.Background(), StartPostgres, m.Run, set)
}

func runMain(
	ctx context.Context,
	start func(context.Context) (*Postgres, error),
	run func() int,
	set func(*Postgres),
) int {
	pg, err := start(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "testsupport: %v\n", err)
		return 1
	}
	set(pg)

	code := run()

	if err := pg.Terminate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "testsupport: stopping postgres: %v\n", err)
		if code == 0 {
			code = 1
		}
	}

	return code
}

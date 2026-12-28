package testsupport_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
)

func TestStartKeycloak_CannotStart_ReturnsError(t *testing.T) {
	t.Parallel()
	withRealm := t.TempDir()
	if err := os.WriteFile(filepath.Join(withRealm, "x-realm.json"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("writing realm file: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name string
		dir  string
	}{
		{"no realm files", t.TempDir()},
		{"context already cancelled", withRealm},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			kc, err := testsupport.StartKeycloak(cancelled, tt.dir)

			if err == nil || kc != nil {
				t.Fatalf("StartKeycloak() = %v, %v, want nil and an error", kc, err)
			}
		})
	}
}

func TestStartKeycloak_MalformedDirPattern_ReportsGlobError(t *testing.T) {
	t.Parallel()

	_, err := testsupport.StartKeycloak(context.Background(), "[")

	if !errors.Is(err, filepath.ErrBadPattern) {
		t.Fatalf("StartKeycloak() error = %v, want filepath.ErrBadPattern", err)
	}
}

func TestStartKeycloak_RealmCannotBeImported_ReturnsErrorWithLogs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken-realm.json"), []byte("not json"), 0o600); err != nil {
		t.Fatalf("writing realm file: %v", err)
	}

	kc, err := testsupport.StartKeycloak(context.Background(), dir)

	if err == nil || kc != nil {
		t.Fatalf("StartKeycloak() = %v, %v, want nil and an error", kc, err)
	}
	if !strings.Contains(err.Error(), "container log tail") {
		t.Errorf("error = %v, want it to say the log tail was printed", err)
	}
}

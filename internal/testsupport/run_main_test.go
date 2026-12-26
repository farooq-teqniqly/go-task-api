package testsupport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"testing"
)

func TestRunMain_Outcomes_ReturnExitCode(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	started := func(stopErr error) func(context.Context) (*Postgres, error) {
		return func(context.Context) (*Postgres, error) {
			return &Postgres{stop: func(context.Context) error { return stopErr }}, nil
		}
	}
	failedStart := func(context.Context) (*Postgres, error) { return nil, errBoom }

	tests := []struct {
		name      string
		start     func(context.Context) (*Postgres, error)
		testsCode int
		want      int
		wantSet   bool
	}{
		{"tests pass and container removed", started(nil), 0, 0, true},
		{"tests fail and container removed", started(nil), 3, 3, true},
		{"tests pass but container removal fails", started(errBoom), 0, 1, true},
		{"tests fail and container removal fails", started(errBoom), 3, 3, true},
		{"container cannot start", failedStart, 0, 1, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var gotSet bool

			got := runMain(context.Background(), tt.start, func() int { return tt.testsCode },
				func(*Postgres) { gotSet = true })

			if got != tt.want {
				t.Errorf("exit code = %d, want %d", got, tt.want)
			}
			if gotSet != tt.wantSet {
				t.Errorf("set called = %t, want %t", gotSet, tt.wantSet)
			}
		})
	}
}

func TestStartPostgres_CanceledContext_ReturnsRuntimeError(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	pg, err := StartPostgres(ctx)

	if err == nil {
		t.Fatal("StartPostgres succeeded with a canceled context")
	}
	if pg != nil {
		t.Error("StartPostgres returned a Postgres alongside an error")
	}
}

type recordingTB struct {
	testing.TB
	cleanups []func()
	errors   []string
	fatals   []string
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }

func (r *recordingTB) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.fatals = append(r.fatals, fmt.Sprintf(format, args...))
	runtime.Goexit()
}

func closedPostgres(t *testing.T) *Postgres {
	t.Helper()
	base, err := url.Parse("postgres://postgres@127.0.0.1:1/postgres")
	if err != nil {
		t.Fatalf("parsing url: %v", err)
	}
	db, err := sql.Open("pgx", base.String())
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("closing database: %v", err)
	}

	return &Postgres{base: base, db: db}
}

func TestNewDatabase_ServerUnreachable_FailsTest(t *testing.T) {
	t.Parallel()
	pg := closedPostgres(t)
	rec := &recordingTB{}

	done := make(chan struct{})
	go func() {
		defer close(done)
		pg.NewDatabase(rec)
	}()
	<-done

	if len(rec.fatals) != 1 {
		t.Fatalf("fatal calls = %v, want exactly one", rec.fatals)
	}
}

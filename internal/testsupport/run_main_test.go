package testsupport

import (
	"context"
	"errors"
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

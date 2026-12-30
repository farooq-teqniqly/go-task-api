package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// sweeps is a keyDeleter that reports each call and returns err.
type sweeps struct {
	called chan time.Time
	err    error
}

func (s sweeps) DeleteExpiredKeys(ctx context.Context, now time.Time) error {
	select {
	case s.called <- now:
	case <-ctx.Done():
	}

	return s.err
}

func awaitSweep(t *testing.T, s sweeps) time.Time {
	t.Helper()
	select {
	case now := <-s.called:
		return now
	case <-time.After(5 * time.Second):
		t.Fatal("no sweep")
		return time.Time{}
	}
}

func TestStartKeySweeper_Running_SweepsAtStartAndEveryIntervalUntilStopped(t *testing.T) {
	t.Parallel()
	db := sweeps{called: make(chan time.Time)}

	stop := startKeySweeper(context.Background(), time.Millisecond, testNow, db, slog.Default())

	for range 2 {
		if got := awaitSweep(t, db); !got.Equal(testNow()) {
			t.Errorf("swept at %v, want %v", got, testNow())
		}
	}
	stop()
	select {
	case <-db.called:
		t.Error("swept after stop returned")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestStartKeySweeper_SweepFails_LogsAndCarriesOn(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	db := sweeps{called: make(chan time.Time), err: errors.New("database is down")}

	stop := startKeySweeper(context.Background(), time.Millisecond, testNow, db,
		slog.New(slog.NewTextHandler(&logs, nil)))
	awaitSweep(t, db)
	awaitSweep(t, db)
	stop()

	if got := logs.String(); !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "database is down") {
		t.Errorf("logs = %q, want an ERROR entry with the failure", got)
	}
}

package main

import (
	"context"
	"log/slog"
	"time"
)

// sweepInterval is how often expired idempotency keys are deleted.
const sweepInterval = time.Hour

// keyDeleter deletes the idempotency keys that have expired at now.
type keyDeleter interface {
	DeleteExpiredKeys(ctx context.Context, now time.Time) error
}

// startKeySweeper deletes expired idempotency keys now and then every interval, until ctx is
// done or the returned function is called. That function waits for the sweeping goroutine to
// exit. The first sweep is at once, so that a process restarted more often than the interval
// still sweeps. A failure is logged and the next interval tries again.
func startKeySweeper(ctx context.Context, interval time.Duration, now func() time.Time, db keyDeleter,
	logger *slog.Logger,
) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			// A sweep cut short by stopping is not a failure.
			if err := db.DeleteExpiredKeys(ctx, now()); err != nil && ctx.Err() == nil {
				logger.ErrorContext(ctx, "sweeping idempotency keys failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

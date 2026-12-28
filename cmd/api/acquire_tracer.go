package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The bounds of DB_SLOW_ACQUIRE_THRESHOLD: how long a wait for a connection may take before it
// is logged.
const (
	defaultSlowAcquire = 25 * time.Millisecond
	minSlowAcquire     = 25 * time.Millisecond
	maxSlowAcquire     = 100 * time.Millisecond
)

// slowAcquireThreshold reads the DB_SLOW_ACQUIRE_THRESHOLD environment variable, a duration
// such as "50ms" from 25ms to 100ms. It defaults to 25ms. Anything else is an error, so a typo
// cannot silently change what is logged.
func slowAcquireThreshold(getenv func(string) string) (time.Duration, error) {
	value := getenv("DB_SLOW_ACQUIRE_THRESHOLD")
	if value == "" {
		return defaultSlowAcquire, nil
	}
	threshold, err := time.ParseDuration(value)
	if err != nil || threshold < minSlowAcquire || threshold > maxSlowAcquire {
		return 0, fmt.Errorf("reading DB_SLOW_ACQUIRE_THRESHOLD: %q is not a duration from %s to %s",
			value, minSlowAcquire, maxSlowAcquire)
	}

	return threshold, nil
}

type (
	acquireStartKey struct{}
	startupKey      struct{}
)

// duringStartup marks ctx as startup's own work, whose acquires are not logged: no request is
// waiting, opening the first connection is slow on a healthy start, and a failure is reported
// by openStore.
func duringStartup(ctx context.Context) context.Context {
	return context.WithValue(ctx, startupKey{}, true)
}

var _ pgxpool.AcquireTracer = queryTracer{}

// TraceAcquireStart notes when the wait for a connection began.
func (queryTracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	if ctx.Value(startupKey{}) != nil {
		return ctx
	}

	return context.WithValue(ctx, acquireStartKey{}, time.Now())
}

// TraceAcquireEnd sends the wait to Sentry as db.pool.acquire_wait, and logs a warning when
// the acquire failed or the wait took at least the threshold. It never logs the error's text, which can name the database host and user. A
// request canceled by its client before the threshold says nothing about the pool, so it is
// not a failure.
func (t queryTracer) TraceAcquireEnd(ctx context.Context, pool *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	start, ok := ctx.Value(acquireStartKey{}).(time.Time)
	if !ok {
		return
	}
	wait := time.Since(start)
	// The meter takes ctx's hub, whose scope adds the signed-in user's id.
	sentry.NewMeter(ctx).Distribution("db.pool.acquire_wait", milliseconds(wait), sentry.WithUnit(sentry.UnitMillisecond))
	failed := data.Err != nil && !errors.Is(data.Err, context.Canceled)
	if !failed && wait < t.slowAcquire {
		return
	}
	message := "slow connection pool acquire"
	if data.Err != nil {
		message = "connection pool acquire failed"
	}
	stat := pool.Stat()
	t.logger.WarnContext(ctx, message, "wait_ms", wait.Milliseconds(),
		"acquired_conns", stat.AcquiredConns(), "max_conns", stat.MaxConns())
}

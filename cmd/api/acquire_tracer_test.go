package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farooq-teqniqly/go-task-api/internal/shared_kernel/requestid"
)

// oneConnectionPool returns a pool of one connection, opened as production opens it, whose
// tracer logs to the returned buffer. The buffer is empty of anything startup logged.
func oneConnectionPool(t *testing.T, threshold time.Duration) (*pgxpool.Pool, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	tracer := queryTracer{logger: newLogger(logs, slog.LevelInfo), slowAcquire: threshold}
	pool, err := connectPool(t.Context(), pg.NewDatabase(t)+"&pool_max_conns=1", 5*time.Second, tracer)
	if err != nil {
		t.Fatalf("connectPool: %v", err)
	}
	t.Cleanup(pool.Close)
	logs.Reset()

	return pool, logs
}

// holdConnection takes the pool's only connection and returns a function that gives it back. The
// test's cleanup gives it back too, before pool.Close, which would otherwise wait for it forever.
func holdConnection(t *testing.T, pool *pgxpool.Pool, logs *syncBuffer) func() {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatalf("holding the connection: %v", err)
	}
	logs.Reset()
	release := sync.OnceFunc(conn.Release)
	t.Cleanup(release)

	return release
}

func TestConnectPool_AcquireWaitsPastThreshold_WarnsOnce(t *testing.T) {
	t.Parallel()
	pool, logs := oneConnectionPool(t, 25*time.Millisecond)
	release := holdConnection(t, pool, logs)
	timer := time.AfterFunc(100*time.Millisecond, release)
	defer timer.Stop()

	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	conn.Release()

	out := logs.String()
	if got := strings.Count(out, "level=WARN"); got != 1 {
		t.Fatalf("warnings = %d, want 1: %q", got, out)
	}
	for _, want := range []string{`msg="slow connection pool acquire"`, "wait_ms=", "acquired_conns=1", "max_conns=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q, want it to contain %q", out, want)
		}
	}
}

func TestConnectPool_AcquireFailsWhileWaiting_WarnsOnce(t *testing.T) {
	t.Parallel()
	pool, logs := oneConnectionPool(t, time.Minute)
	holdConnection(t, pool, logs)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	_, err := pool.Acquire(ctx)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Acquire() error = %v, want a deadline exceeded", err)
	}
	out := logs.String()
	if got := strings.Count(out, "level=WARN"); got != 1 {
		t.Fatalf("warnings = %d, want 1: %q", got, out)
	}
	if !strings.Contains(out, `msg="connection pool acquire failed"`) || strings.Contains(out, err.Error()) {
		t.Errorf("log %q, want the failure without the error's text", out)
	}
}

// A real acquire cannot be made to fail at a chosen time, so these call the tracer as pgx does.
func TestQueryTracer_AcquireEnd_WarnsOnlyForSlowOrFailedAcquires(t *testing.T) {
	t.Parallel()
	const threshold = 500 * time.Millisecond

	tests := []struct {
		name string
		wait time.Duration
		err  error
		want bool
	}{
		{name: "quick success"},
		{name: "quick failure", err: errors.New("secret-host"), want: true},
		{name: "quickly canceled by the client", err: context.Canceled},
		{name: "canceled after the threshold", wait: 2 * threshold, err: context.Canceled, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool, logs := oneConnectionPool(t, threshold)
			tracer := queryTracer{logger: newLogger(logs, slog.LevelInfo), slowAcquire: threshold}

			ctx := tracer.TraceAcquireStart(t.Context(), pool, pgxpool.TraceAcquireStartData{})
			time.Sleep(tt.wait)
			tracer.TraceAcquireEnd(ctx, pool, pgxpool.TraceAcquireEndData{Err: tt.err})

			out := logs.String()
			if got := strings.Contains(out, "level=WARN"); got != tt.want {
				t.Errorf("warned = %v, want %v: %q", got, tt.want, out)
			}
			if strings.Contains(out, "secret-host") {
				t.Errorf("log %q, want it without the error's text", out)
			}
		})
	}
}

func TestSlowAcquireThreshold_Value_IsReadWithinRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   string
		want    time.Duration
		wantErr bool
	}{
		{name: "unset", value: "", want: 25 * time.Millisecond},
		{name: "lowest", value: "25ms", want: 25 * time.Millisecond},
		{name: "highest", value: "100ms", want: 100 * time.Millisecond},
		{name: "below the range", value: "24ms", wantErr: true},
		{name: "above the range", value: "101ms", wantErr: true},
		{name: "no unit", value: "50", wantErr: true},
		{name: "not a duration", value: "slow", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := slowAcquireThreshold(func(key string) string {
				if key == "DB_SLOW_ACQUIRE_THRESHOLD" {
					return tt.value
				}
				return ""
			})

			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("slowAcquireThreshold(%q) = %v, %v; want %v, error %v", tt.value, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestOpenStore_SlowAcquireThresholdOutOfRange_ReturnsError(t *testing.T) {
	t.Parallel()

	db, _, err := openStore(context.Background(), func(key string) string {
		return map[string]string{"DATABASE_URL": pg.NewDatabase(t), "DB_SLOW_ACQUIRE_THRESHOLD": "1s"}[key]
	}, 5*time.Second, slog.Default())

	if err == nil || db != nil || !strings.Contains(err.Error(), "DB_SLOW_ACQUIRE_THRESHOLD") {
		t.Errorf("openStore() = %v, %v; want nil store and an error naming the variable", db, err)
	}
}

func TestConnectPool_WarningFromARequest_CarriesItsRequestID(t *testing.T) {
	t.Parallel()
	pool, logs := oneConnectionPool(t, 25*time.Millisecond)
	holdConnection(t, pool, logs)
	handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Millisecond)
		defer cancel()
		_, _ = pool.Acquire(ctx) // fails: the connection is held
	}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/tasks", nil)
	r.Header.Set("X-Request-ID", "waited-1")

	handler.ServeHTTP(httptest.NewRecorder(), r)

	if out := logs.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "request_id=waited-1") {
		t.Errorf("log %q, want a warning with request_id=waited-1", out)
	}
}

// A threshold of zero makes every traced acquire slow.
func TestConnectPool_Startup_WritesNoAcquireWarning(t *testing.T) {
	t.Parallel()
	logs := &syncBuffer{}
	tracer := queryTracer{logger: newLogger(logs, slog.LevelInfo)}

	pool, err := connectPool(t.Context(), pg.NewDatabase(t), 5*time.Second, tracer)
	if err != nil {
		t.Fatalf("connectPool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := migratePool(t.Context(), pool); err != nil {
		t.Fatalf("migratePool: %v", err)
	}

	if out := logs.String(); out != "" {
		t.Errorf("log %q, want no acquire warning at startup", out)
	}
}

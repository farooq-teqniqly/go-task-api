package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
)

func TestSentryOptions_Environment_ReturnsExpectedSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		env         map[string]string
		enabled     bool
		environment string
		rate        float64
	}{
		{name: "no dsn", env: nil, environment: "development", rate: 1},
		{name: "dsn only", env: map[string]string{"SENTRY_DSN": testDSN}, enabled: true, environment: "development", rate: 1},
		{name: "production", env: map[string]string{"SENTRY_DSN": testDSN, "SENTRY_ENVIRONMENT": "production"}, enabled: true, environment: "production", rate: 0.1},
		{name: "explicit rate", env: map[string]string{"SENTRY_DSN": testDSN, "SENTRY_TRACES_SAMPLE_RATE": "0.5"}, enabled: true, environment: "development", rate: 0.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			options, rate, enabled, err := sentryOptions(func(key string) string { return tt.env[key] })

			if err != nil {
				t.Fatalf("sentryOptions: %v", err)
			}
			if enabled != tt.enabled || options.Environment != tt.environment || rate != tt.rate {
				t.Errorf("got enabled=%v environment=%q rate=%v", enabled, options.Environment, rate)
			}
		})
	}
}

func TestSentryOptions_BadSampleRate_ReturnsError(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"often", "-0.1", "1.5", "NaN"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"SENTRY_DSN": testDSN, "SENTRY_TRACES_SAMPLE_RATE": value}

			_, _, _, err := sentryOptions(func(key string) string { return env[key] })

			if err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestSentryEventHandler_ErrorRecord_CapturesException(t *testing.T) {
	t.Parallel()

	ctx, transport := contextWithSentry(t)
	logger := slog.New(newSentryEventHandler()).With("component", "test")

	logger.ErrorContext(ctx, "request failed", "error", errors.New("boom"))

	events := transport.Events()
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	event := events[0]
	if len(event.Exception) == 0 || event.Exception[len(event.Exception)-1].Value != "boom" {
		t.Errorf("exception = %+v, want value boom", event.Exception)
	}
	if got := event.Contexts["log"]["message"]; got != "request failed" {
		t.Errorf("message = %v", got)
	}
	if got := event.Contexts["log"]["component"]; got != "test" {
		t.Errorf("component = %v", got)
	}
}

func TestSentryEventHandler_ErrorRecordWithoutError_CapturesMessage(t *testing.T) {
	t.Parallel()

	ctx, transport := contextWithSentry(t)

	slog.New(newSentryEventHandler()).ErrorContext(ctx, "no signed-in user")

	events := transport.Events()
	if len(events) != 1 || events[0].Message != "no signed-in user" {
		t.Errorf("events = %+v", events)
	}
}

func TestSentryEventHandler_ErrorAsText_CapturesException(t *testing.T) {
	t.Parallel()

	ctx, transport := contextWithSentry(t)

	slog.New(newSentryEventHandler()).ErrorContext(ctx, "request rejected", "error", "fetching keys: boom")

	events := transport.Events()
	if len(events) != 1 || len(events[0].Exception) == 0 {
		t.Fatalf("events = %+v, want one with an exception", events)
	}
	if got := events[0].Exception[len(events[0].Exception)-1].Value; got != "fetching keys: boom" {
		t.Errorf("exception value = %q", got)
	}
}

func TestSentryEventHandler_BelowError_CapturesNothing(t *testing.T) {
	t.Parallel()

	ctx, transport := contextWithSentry(t)

	slog.New(newSentryEventHandler()).WarnContext(ctx, "retrying", "error", errors.New("boom"))

	if n := len(transport.Events()); n != 0 {
		t.Errorf("got %d events, want 0", n)
	}
}

func TestSentryOptions_Events_PointAtTheCodeThatFailed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		raise func(context.Context)
	}{
		{name: "logged error", raise: func(ctx context.Context) {
			newLogger(io.Discard, slog.LevelInfo, newSentryEventHandler()).ErrorContext(ctx, "failed", "error", errors.New("boom"))
		}},
		{name: "logged message", raise: func(ctx context.Context) {
			newLogger(io.Discard, slog.LevelInfo, newSentryEventHandler()).ErrorContext(ctx, "failed")
		}},
		{name: "panic with a string", raise: func(ctx context.Context) {
			defer func() { _ = recover() }() // the panic continues past the middleware by design
			sentryMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("kaboom") })).
				ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/tasks", nil))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			options, _, _, err := sentryOptions(func(key string) string { return map[string]string{"SENTRY_DSN": testDSN}[key] })
			if err != nil {
				t.Fatalf("sentryOptions: %v", err)
			}
			transport := &sentry.MockTransport{}
			options.Transport = transport
			client, err := sentry.NewClient(options)
			if err != nil {
				t.Fatalf("creating the Sentry client: %v", err)
			}

			tt.raise(sentry.SetHubOnContext(t.Context(), sentry.NewHub(client, sentry.NewScope())))
			client.Flush(sentryFlushTimeout)

			frames := errorFrames(transport.Events())
			if len(frames) == 0 {
				t.Fatal("no stack trace captured")
			}
			if last := frames[len(frames)-1]; !strings.HasSuffix(cmp.Or(last.AbsPath, last.Filename), "sentry_test.go") {
				t.Errorf("last frame is %s in %s", last.Function, cmp.Or(last.AbsPath, last.Filename))
			}
		})
	}
}

// A binary built with -trimpath, as the image is, sets only Filename on its frames.
func TestSentryOptions_LoggingFrames_AreTrimmed(t *testing.T) {
	t.Parallel()

	const path = "github.com/farooq-teqniqly/go-task-api/cmd/api/sentry.go"
	tests := []struct {
		name  string
		frame sentry.Frame
	}{
		{name: "absolute path", frame: sentry.Frame{Module: "main", AbsPath: "/src/cmd/api/sentry.go"}},
		{name: "trimmed path", frame: sentry.Frame{Module: "main", Filename: path}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			options, _, _, err := sentryOptions(func(string) string { return "" })
			if err != nil {
				t.Fatalf("sentryOptions: %v", err)
			}
			caller := sentry.Frame{Module: "main", Function: "caller"}
			event := &sentry.Event{Exception: []sentry.Exception{{Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{caller, tt.frame}}}}}

			frames := options.BeforeSend(event, nil).Exception[0].Stacktrace.Frames

			if len(frames) != 1 || frames[0].Function != caller.Function {
				t.Errorf("got frames %+v, want only the caller", frames)
			}
		})
	}
}

func TestSentryOptions_RequestWithQuery_SendsNoQueryValues(t *testing.T) {
	t.Parallel()

	options, _, _, err := sentryOptions(func(key string) string { return map[string]string{"SENTRY_DSN": testDSN}[key] })
	if err != nil {
		t.Fatalf("sentryOptions: %v", err)
	}
	transport := &sentry.MockTransport{}
	options.Transport = transport
	client, err := sentry.NewClient(options)
	if err != nil {
		t.Fatalf("creating the Sentry client: %v", err)
	}
	ctx := sentry.SetHubOnContext(t.Context(), sentry.NewHub(client, sentry.NewScope()))
	handler := sentryMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		slog.New(newSentryEventHandler()).ErrorContext(r.Context(), "failed", "error", errors.New("boom"))
	}))
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/tasks?email=alice@example.com", nil)

	handler.ServeHTTP(httptest.NewRecorder(), r)
	client.Flush(sentryFlushTimeout)

	events := transport.Events()
	if len(events) != 2 {
		t.Fatalf("got %d events, want an error and a transaction", len(events))
	}
	for _, event := range events {
		body, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("encoding the event: %v", err)
		}
		if strings.Contains(string(body), "alice") {
			t.Errorf("query value sent in %q event: %s", event.Type, body)
		}
	}
}

// errorFrames returns the stack frames of the first error event, skipping traces.
func errorFrames(events []*sentry.Event) []sentry.Frame {
	for _, event := range events {
		if event.Level == sentry.LevelInfo || event.Type == "transaction" {
			continue
		}
		for _, exception := range event.Exception {
			if exception.Stacktrace != nil {
				return exception.Stacktrace.Frames
			}
		}
		for _, thread := range event.Threads {
			if thread.Stacktrace != nil {
				return thread.Stacktrace.Frames
			}
		}
	}

	return nil
}

func TestSentryMiddleware_Panic_CapturesEventWithoutCredentialsOrBody(t *testing.T) {
	t.Parallel()

	ctx, transport := contextWithSentry(t)
	handler := sentryMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body) // the body is read so the SDK has the chance to keep it
		panic("kaboom")
	}))
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/tasks", strings.NewReader(`{"title":"secret-title"}`))
	r.Header.Set("Authorization", "Bearer secret-token")

	func() {
		defer func() {
			if recover() == nil {
				t.Error("want the panic to continue to the caller")
			}
		}()
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}()

	events := transport.Events()
	if len(events) == 0 {
		t.Fatal("no event captured")
	}
	for _, event := range events {
		if event.Request == nil {
			continue
		}
		if event.Request.Data != "" {
			t.Errorf("request body sent: %q", event.Request.Data)
		}
		for name, value := range event.Request.Headers {
			if strings.Contains(value, "secret-token") {
				t.Errorf("credential sent in header %s", name)
			}
		}
	}
}

func TestTransactionName_PathWithID_ReplacesTheID(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, in, want string }{
		{name: "task", in: "GET /tasks/TASK-abc", want: "GET /tasks/{id}"},
		{name: "action", in: "POST /tasks/TASK-abc/complete", want: "POST /tasks/{id}/complete"},
		{name: "invalid id", in: "GET /tasks/nope", want: "GET /tasks/{id}"},
		{name: "collection", in: "GET /tasks", want: "GET /tasks"},
		{name: "users", in: "GET /users", want: "GET /users"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := transactionName(tt.in)

			if got != tt.want {
				t.Errorf("transactionName(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestSampleRate_HealthChecks_AreNotSampled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		span string
		want float64
	}{
		{name: "readiness", span: "GET /readyz", want: 0},
		{name: "liveness", span: "GET /openapi.yaml", want: 0},
		{name: "api", span: "GET /tasks", want: 0.25},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := sampleRate(tt.span, 0.25)

			if got != tt.want {
				t.Errorf("sampleRate(%q) = %v, want %v", tt.span, got, tt.want)
			}
		})
	}
}

const testDSN = "https://key@example.invalid/1"

// contextWithSentry returns a context whose Sentry hub records events in memory.
func contextWithSentry(t *testing.T) (context.Context, *sentry.MockTransport) {
	t.Helper()
	transport := &sentry.MockTransport{}
	client, err := sentry.NewClient(sentry.ClientOptions{Dsn: testDSN, Transport: transport})
	if err != nil {
		t.Fatalf("creating the Sentry client: %v", err)
	}

	return sentry.SetHubOnContext(t.Context(), sentry.NewHub(client, sentry.NewScope())), transport
}

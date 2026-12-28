package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	sentryhttp "github.com/getsentry/sentry-go/http"
	sentryslog "github.com/getsentry/sentry-go/slog"

	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

const (
	developmentEnvironment = "development"
	developmentSampleRate  = 1.0
	productionSampleRate   = 0.1
	sentryFlushTimeout     = 2 * time.Second
)

var taskIDSegment = regexp.MustCompile(`^(\S+ /tasks/)[^/]+`)

// sentryOptions reads SENTRY_DSN, SENTRY_ENVIRONMENT (default development),
// SENTRY_TRACES_SAMPLE_RATE (default 1 in development and 0.1 elsewhere). It returns the
// client options, the trace sample rate, and whether Sentry is on, which it is only with a
// DSN. The SDK reads SENTRY_RELEASE itself. No DataCollection or SendDefaultPII is set, so
// request bodies, cookies and credential headers are not sent. Query strings are removed
// from every event, because the SDK drops only values with credential-like names.
func sentryOptions(getenv func(string) string) (sentry.ClientOptions, float64, bool, error) {
	environment := getenv("SENTRY_ENVIRONMENT")
	if environment == "" {
		environment = developmentEnvironment
	}
	rate := productionSampleRate
	if environment == developmentEnvironment {
		rate = developmentSampleRate
	}
	if value := getenv("SENTRY_TRACES_SAMPLE_RATE"); value != "" {
		parsed, err := strconv.ParseFloat(value, 64)
		// Written as a negation so that NaN is rejected too.
		if err != nil || !(parsed >= 0 && parsed <= 1) {
			return sentry.ClientOptions{}, 0, false, fmt.Errorf("reading SENTRY_TRACES_SAMPLE_RATE: %q is not a number from 0 to 1", value)
		}
		rate = parsed
	}

	dsn := getenv("SENTRY_DSN")
	options := sentry.ClientOptions{
		Dsn:         dsn,
		Environment: environment,
		// Without this a logged message, or a panic with a string, has no stack trace.
		AttachStacktrace: true,
		EnableTracing:    true,
		BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			trimLoggingFrames(event)
			removeQuery(event)
			return event
		},
		TracesSampler: func(c sentry.SamplingContext) float64 { return sampleRate(c.Span.Name, rate) },
		BeforeSendTransaction: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			event.Transaction = transactionName(event.Transaction)
			removeQuery(event)
			return event
		},
	}

	return options, rate, dsn != "", nil
}

// removeQuery drops the query string of the event's request, which holds whatever the
// client chose to send, such as an email address.
func removeQuery(event *sentry.Event) {
	if event.Request != nil {
		event.Request.QueryString = ""
	}
}

// trimLoggingFrames drops the logging calls from the end of each stack trace, so that an
// issue points at the code that logged the error and not at the handler that reported it.
func trimLoggingFrames(event *sentry.Event) {
	var traces []*sentry.Stacktrace
	for _, exception := range event.Exception {
		traces = append(traces, exception.Stacktrace)
	}
	for _, thread := range event.Threads {
		traces = append(traces, thread.Stacktrace)
	}
	for _, trace := range traces {
		if trace == nil {
			continue
		}
		for len(trace.Frames) > 0 && isLoggingFrame(trace.Frames[len(trace.Frames)-1]) {
			trace.Frames = trace.Frames[:len(trace.Frames)-1]
		}
	}
}

func isLoggingFrame(f sentry.Frame) bool {
	return f.Module == "log/slog" ||
		strings.HasSuffix(f.Module, "/shared_kernel/logcontext") ||
		strings.HasSuffix(f.Module, "/shared_kernel/requestid") ||
		// A binary built with -trimpath sets only Filename.
		strings.HasSuffix(cmp.Or(f.AbsPath, f.Filename), "cmd/api/sentry.go")
}

// sampleRate leaves the health checks out of tracing, because probes call them every few
// seconds.
func sampleRate(span string, rate float64) float64 {
	if strings.HasSuffix(span, " /readyz") || strings.HasSuffix(span, " /openapi.yaml") {
		return 0
	}

	return rate
}

// transactionName replaces the task id in a transaction name, so that all requests to one
// route are grouped. The SDK cannot read the route pattern here, because sign-in hands the
// mux a copy of the request.
func transactionName(name string) string {
	return taskIDSegment.ReplaceAllString(name, "${1}{id}")
}

// sentryMiddleware traces each request and reports a panic, which then continues to the
// caller as before.
func sentryMiddleware(next http.Handler) http.Handler {
	return sentryhttp.New(sentryhttp.Options{Repanic: true}).Handle(next)
}

// sentryUser puts the signed-in user's id on the request's Sentry hub, so that its trace and
// any panic say who made it. Only the id is set, never the email. It does nothing without a
// user or a hub, so put it inside sign-in.
func sentryUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, signedIn := userhttp.UserFromContext(r.Context())
		if hub := sentry.GetHubFromContext(r.Context()); signedIn && hub != nil {
			hub.Scope().SetUser(sentry.User{ID: user.ID.String()})
		}
		next.ServeHTTP(w, r)
	})
}

// sentryHandlers returns the log handlers that send to Sentry: one for structured logs, at
// level and above but never debug, and one that raises an issue for each error.
func sentryHandlers(level slog.Level) []slog.Handler {
	levels := slices.DeleteFunc(
		[]slog.Level{slog.LevelInfo, slog.LevelWarn, slog.LevelError},
		func(l slog.Level) bool { return l < level })
	logs := sentryslog.Option{LogLevel: levels}.NewSentryHandler(context.Background())

	return []slog.Handler{logs, newSentryEventHandler()}
}

// sentryEventHandler raises a Sentry issue for each record at error level. The SDK's slog
// handler only sends logs, and most faults here are returned errors that are logged, not
// panics.
type sentryEventHandler struct {
	attrs  map[string]any
	err    error
	prefix string
}

func newSentryEventHandler() slog.Handler {
	return sentryEventHandler{}
}

// Enabled reports whether level is error or above.
func (h sentryEventHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelError
}

// Handle sends the record's error, or its message when it has none, with the other
// attributes as context.
func (h sentryEventHandler) Handle(ctx context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		h = h.with(a)
		return true
	})

	hub := sentry.GetHubFromContext(ctx)
	if hub == nil {
		hub = sentry.CurrentHub()
	}
	fields := maps.Clone(h.attrs)
	if fields == nil {
		fields = map[string]any{}
	}
	fields["message"] = r.Message

	hub.WithScope(func(scope *sentry.Scope) {
		scope.SetLevel(sentry.LevelError)
		scope.SetContext("log", fields)
		if h.err != nil {
			hub.CaptureException(h.err)
			return
		}
		hub.CaptureMessage(r.Message)
	})

	return nil
}

// WithAttrs returns a handler that also sends attrs.
func (h sentryEventHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	for _, a := range attrs {
		h = h.with(a)
	}

	return h
}

// WithGroup returns a handler that prefixes later attribute keys with name.
func (h sentryEventHandler) WithGroup(name string) slog.Handler {
	if name != "" {
		h.prefix += name + "."
	}

	return h
}

// with returns a copy of h that carries a. The first error value, or text under the key
// error, becomes the exception.
func (h sentryEventHandler) with(a slog.Attr) sentryEventHandler {
	value := a.Value.Resolve()
	if h.err == nil {
		if err, ok := value.Any().(error); ok {
			h.err = err
		} else if a.Key == "error" && value.Kind() == slog.KindString {
			h.err = errors.New(value.String())
		}
	}
	h.attrs = maps.Clone(h.attrs)
	if h.attrs == nil {
		h.attrs = map[string]any{}
	}
	h.attrs[h.prefix+a.Key] = value.String()

	return h
}

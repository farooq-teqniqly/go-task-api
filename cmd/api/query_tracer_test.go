package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jackc/pgx/v5"

	"github.com/farooq-teqniqly/go-task-api/internal/testsupport"
	userhttp "github.com/farooq-teqniqly/go-task-api/internal/user_management/infrastructure/http"
)

func TestNewHandler_TracedRequest_QueriesAreChildSpansWithoutArguments(t *testing.T) {
	t.Parallel()

	issuer := testsupport.NewIssuer(t)
	db, closeStore, err := openStore(context.Background(), envWith(pg.NewDatabase(t)), 5*time.Second, slog.Default())
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t.Cleanup(closeStore)
	cfg := userhttp.Config{Issuer: issuer.URL, Audience: audience, KeysURL: issuer.KeysURL}
	handler, err := newHandler(testNow, db, cfg, slog.Default())
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	ctx, client, transport := contextWithProductionSentry(t)
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/tasks", strings.NewReader(`{"title":"secret-title"}`))
	r.Header.Set("Authorization", "Bearer "+tokenFor(t, issuer, "ada", "subscriber"))
	w := httptest.NewRecorder()

	sentryMiddleware(handler).ServeHTTP(w, r)
	client.Flush(sentryFlushTimeout)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", w.Code, http.StatusCreated, w.Body)
	}
	transaction := eventOfType(t, transport.Events(), "transaction")
	root := transaction.Contexts["trace"]["span_id"]
	var inserted bool
	for _, span := range transaction.Spans {
		if span.Op != querySpanOp || span.ParentSpanID != root || span.Status != sentry.SpanStatusOK {
			t.Errorf("span = op %q, parent %v, status %v", span.Op, span.ParentSpanID, span.Status)
		}
		inserted = inserted || strings.HasPrefix(span.Description, "INSERT INTO task_management.tasks ")
	}
	if !inserted {
		t.Errorf("no span for the task insert in %d spans", len(transaction.Spans))
	}
	spans, err := json.Marshal(transaction.Spans)
	if err != nil {
		t.Fatalf("encoding the spans: %v", err)
	}
	for _, value := range []string{"secret-title", "@", "USER-", "TASK-", issuer.URL} {
		if strings.Contains(string(spans), value) {
			t.Errorf("argument value %q is in the spans: %s", value, spans)
		}
	}
}

func TestQueryTracer_FailedQuery_MarksTheSpanWithoutTheErrorText(t *testing.T) {
	t.Parallel()

	ctx, client, transport := contextWithProductionSentry(t)
	transaction := sentry.StartTransaction(ctx, "GET /tasks")
	var tracer queryTracer

	queryCtx := tracer.TraceQueryStart(transaction.Context(), nil, pgx.TraceQueryStartData{SQL: "SELECT 1"})
	tracer.TraceQueryEnd(queryCtx, nil, pgx.TraceQueryEndData{Err: errors.New("secret-value")})
	transaction.Finish()
	client.Flush(sentryFlushTimeout)

	spans := eventOfType(t, transport.Events(), "transaction").Spans
	if len(spans) != 1 || spans[0].Status != sentry.SpanStatusInternalError {
		t.Fatalf("spans = %+v, want one failed span", spans)
	}
	body, err := json.Marshal(spans)
	if err != nil {
		t.Fatalf("encoding the spans: %v", err)
	}
	if strings.Contains(string(body), "secret-value") {
		t.Errorf("error text is in the span: %s", body)
	}
}

// Without a DSN the SDK still hands out transactions, but never samples them.
func TestQueryTracer_NoSampledTrace_AddsNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		start func(context.Context) context.Context
	}{
		{name: "no transaction", start: func(ctx context.Context) context.Context { return ctx }},
		{name: "unsampled transaction", start: func(ctx context.Context) context.Context {
			return sentry.StartTransaction(ctx, "GET /readyz", sentry.WithSpanSampled(sentry.SampledFalse)).Context()
		}},
		{name: "sentry off", start: func(ctx context.Context) context.Context {
			return sentry.StartTransaction(sentry.SetHubOnContext(ctx, sentry.NewHub(nil, sentry.NewScope())), "GET /tasks").Context()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := tt.start(t.Context())
			var tracer queryTracer

			got := tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "SELECT 1"})
			tracer.TraceQueryEnd(got, nil, pgx.TraceQueryEndData{})

			if got != ctx {
				t.Error("want the context unchanged, with no span started")
			}
			if span := sentry.SpanFromContext(ctx); span != nil && !span.EndTime.IsZero() {
				t.Error("want the caller's span left unfinished")
			}
		})
	}
}

package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jackc/pgx/v5"
)

// querySpanOp is the operation name that puts a span in Sentry's database views.
const querySpanOp = "db.sql.query"

type querySpanKey struct{}

// queryTracer is the pool's tracer. As a pgx.QueryTracer it adds a span to the request's trace
// for each query, and as a pgxpool.AcquireTracer it measures the wait for a connection and logs slow and failed
// acquires. A
// span carries the SQL text, whose values are all placeholders, and never the arguments or
// the database's error text, both of which can hold titles and email addresses.
type queryTracer struct {
	logger      *slog.Logger
	slowAcquire time.Duration
}

var _ pgx.QueryTracer = queryTracer{}

// TraceQueryStart starts the query's span. It does nothing without a sampled trace, so there
// are no spans with Sentry off or for queries made outside a request.
func (queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	parent := sentry.SpanFromContext(ctx)
	if parent == nil || !parent.Sampled.Bool() {
		return ctx
	}
	span := sentry.StartSpan(ctx, querySpanOp, sentry.WithDescription(data.SQL))
	span.SetData("db.system", "postgresql")

	return context.WithValue(span.Context(), querySpanKey{}, span)
}

// TraceQueryEnd finishes the span that TraceQueryStart started, if it started one.
func (queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	// Not sentry.SpanFromContext, which would give the request's own span when none was started.
	span, ok := ctx.Value(querySpanKey{}).(*sentry.Span)
	if !ok {
		return
	}
	span.Status = sentry.SpanStatusOK
	if data.Err != nil {
		span.Status = sentry.SpanStatusInternalError
	}
	span.Finish()
}

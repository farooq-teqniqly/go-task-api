package requestid

import (
	"context"
	"log/slog"
)

const logKey = "request_id"

type logHandler struct{ slog.Handler }

// NewLogHandler wraps inner so that a record logged with a context that carries a request
// id gets a request_id attribute. It only works for the *Context logging methods, such as
// logger.InfoContext(ctx, ...), because a plain logger.Info has no context to read the id
// from. Inside a group opened with WithGroup, the attribute lands in that group.
func NewLogHandler(inner slog.Handler) slog.Handler {
	return logHandler{inner}
}

// Handle adds the request id, if ctx has one, and passes the record to the inner handler.
func (h logHandler) Handle(ctx context.Context, r slog.Record) error {
	if id, ok := FromContext(ctx); ok {
		r = r.Clone()
		r.AddAttrs(slog.String(logKey, id))
	}

	return h.Handler.Handle(ctx, r)
}

// WithAttrs returns a handler that keeps adding the request id and also logs attrs.
func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

// WithGroup returns a handler that keeps adding the request id and also opens group name.
func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}

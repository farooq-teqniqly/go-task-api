// Package logcontext lets code deep in a request add attributes to every log entry of that
// request, including entries written by middleware further out, such as the access log.
//
// A context.Context only passes values inward, unlike HttpContext.Items in .NET, which every
// middleware shares. So the context carries a mutable slot that Middleware creates on the way
// in, and Add fills later.
package logcontext

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"
)

type slot struct {
	mu    sync.Mutex // guards attrs
	attrs []slog.Attr
}

type slotKey struct{}

// NewContext returns a copy of ctx that can collect attributes.
func NewContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, slotKey{}, &slot{})
}

// Add adds attr to the log entries of ctx, and of every context that shares its slot. It does
// nothing if ctx did not come from NewContext.
func Add(ctx context.Context, attr slog.Attr) {
	s, ok := ctx.Value(slotKey{}).(*slot)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attrs = append(s.attrs, attr)
}

// Middleware gives each request its own slot. Put it outside every middleware whose entries
// should carry what is added.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(NewContext(r.Context())))
	})
}

type logHandler struct{ slog.Handler }

// NewLogHandler wraps inner so that a record logged with a context that has a slot gets the
// attributes added to it. It only works for the *Context logging methods, and inside a group
// opened with WithGroup the attributes land in that group.
func NewLogHandler(inner slog.Handler) slog.Handler {
	return logHandler{inner}
}

// Handle adds the attributes of ctx and passes the record to the inner handler.
func (h logHandler) Handle(ctx context.Context, r slog.Record) error {
	if s, ok := ctx.Value(slotKey{}).(*slot); ok {
		s.mu.Lock()
		attrs := slices.Clone(s.attrs)
		s.mu.Unlock()
		r = r.Clone()
		r.AddAttrs(attrs...)
	}

	return h.Handler.Handle(ctx, r)
}

// WithAttrs returns a handler that keeps adding the context's attributes and also logs attrs.
func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

// WithGroup returns a handler that keeps adding the context's attributes and opens group name.
func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}

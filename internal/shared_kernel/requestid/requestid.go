// Package requestid gives every HTTP request an id that follows it through the request
// context and into the logs. A caller can send its own id in the X-Request-ID header; the
// server otherwise generates one. Either way the id is echoed in the response, so a caller
// can quote it when reporting a problem.
package requestid

import (
	"context"
	"crypto/rand"
	"net/http"
)

// Header is the name of the request and response header that carries the id.
const Header = "X-Request-ID"

// maxLength bounds an id a caller sends. It is generous for a UUID or a trace id and small
// enough that an id cannot bloat every log line.
const maxLength = 128

type contextKey struct{}

// NewContext returns a copy of ctx that carries id.
func NewContext(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// FromContext returns the id that NewContext stored in ctx, and false if there is none.
func FromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(contextKey{}).(string)

	return id, ok
}

// Middleware gives each request an id, stores it in the request context, and sets it on the
// response before next runs, so every response has it, including one the router answers
// itself. A valid id from the caller is kept; a missing or invalid one is replaced with a
// generated id. It is like ASP.NET middleware that sets HttpContext.TraceIdentifier.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(Header)
		if !valid(id) {
			id = rand.Text()
		}

		w.Header().Set(Header, id)
		next.ServeHTTP(w, r.WithContext(NewContext(r.Context(), id)))
	})
}

// valid reports whether id is safe to put in a header and a log line: 1 to maxLength
// characters from letters, digits, dot, underscore and dash. The caller controls the value,
// so anything else, such as a newline that could forge a log line, is rejected.
func valid(id string) bool {
	if id == "" || len(id) > maxLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '-':
		default:
			return false
		}
	}

	return true
}

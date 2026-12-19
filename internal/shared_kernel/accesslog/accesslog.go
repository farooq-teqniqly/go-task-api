// Package accesslog logs one line per completed HTTP request, at Debug level so it stays
// quiet unless the log level is lowered.
package accesslog

import (
	"log/slog"
	"net/http"
	"time"
)

// Middleware logs the method, path, status and duration of each request that next serves,
// at Debug level, after the response is written. The query string is left out because it
// can carry values that do not belong in a log. Put it inside requestid.Middleware so the
// entry carries the request id; with requestid.NewLogHandler on logger, it does.
func Middleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		logger.DebugContext(r.Context(), "request completed",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration", time.Since(start),
		)
	})
}

// statusRecorder remembers the status the handler sent. The status is 200 until
// WriteHeader says otherwise, which is also what net/http sends when a handler writes a
// body without calling WriteHeader.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach the real writer for Flush and deadlines.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

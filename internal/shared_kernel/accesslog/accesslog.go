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
// entry carries the request id; with requestid.NewLogHandler on logger, it does. A request
// whose handler panics is still logged, as status 500 unless a status was already sent.
func Middleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}

		defer func() {
			status := rec.status
			if status == 0 {
				status = http.StatusOK
				if p := recover(); p != nil {
					logRequest(logger, r, http.StatusInternalServerError, start)
					panic(p)
				}
			}
			logRequest(logger, r, status, start)
		}()

		next.ServeHTTP(rec, r)
	})
}

func logRequest(logger *slog.Logger, r *http.Request, status int, start time.Time) {
	logger.DebugContext(r.Context(), "request completed",
		"method", r.Method,
		"path", r.URL.Path,
		"status", status,
		"duration", time.Since(start),
	)
}

// statusRecorder remembers the final status the client was sent. It stays zero until a
// final status is sent, and the first one wins, as in net/http: a later WriteHeader call is
// ignored by the server, so it must be ignored here too. A body write without WriteHeader
// sends an implicit 200, and informational 1xx statuses are not final.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	if s.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		s.status = status
	}
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}

	return s.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer for Flush and deadlines.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

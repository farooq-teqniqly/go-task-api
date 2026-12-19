// Package safeheaders marks every HTTP response as uncacheable and not to be sniffed.
package safeheaders

import "net/http"

// Middleware sets Cache-Control: no-store and X-Content-Type-Options: nosniff on the
// response before next runs, so every response that next or the router answers has them,
// including a 404 or 405 from the router. The API returns per-owner data, so no cache may
// keep a copy, and a client must not guess a content type other than the one sent.
//
// The headers are defaults, not enforced: a handler that sets either one itself replaces
// the value. A response that net/http writes before any handler runs, such as a 400 for a
// malformed request or a 431, never reaches the middleware and has neither header.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// Package safeheaders marks every HTTP response as uncacheable and not to be sniffed.
package safeheaders

import "net/http"

// Middleware sets Cache-Control: no-store and X-Content-Type-Options: nosniff on the
// response before next runs, so every response has them, including one the router or an
// earlier middleware answers itself. The API returns per-owner data, so no cache may keep a
// copy, and a client must not guess a content type other than the one sent.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

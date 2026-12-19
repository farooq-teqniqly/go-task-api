// Package openapi holds the hand-written OpenAPI description of the HTTP API and serves it.
// The document lives beside this file because go:embed cannot reach a parent directory.
package openapi

import (
	_ "embed" // for go:embed
	"log/slog"
	"net/http"
	"strconv"
)

const path = "/openapi.yaml"

//go:embed openapi.yaml
var document []byte

// Mount returns a handler that serves the OpenAPI document at /openapi.yaml and passes
// every other request to next. The document needs no owner. GET and HEAD get 200; any
// other method gets 405.
//
// It wraps next instead of registering a route in an outer ServeMux, which would redirect
// non-canonical paths itself, bypassing whatever next does for them. It sets no
// Cache-Control or nosniff header of its own; safeheaders.Middleware does that for every
// response.
func Mount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			next.ServeHTTP(w, r)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		w.Header().Set("Content-Type", "application/yaml")
		// Without it net/http chunks a GET this large and tells a HEAD nothing about the size.
		w.Header().Set("Content-Length", strconv.Itoa(len(document)))
		if _, err := w.Write(document); err != nil {
			slog.Warn("writing the OpenAPI document", "error", err)
		}
	})
}

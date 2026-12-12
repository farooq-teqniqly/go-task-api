package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	nethttp "net/http"
)

func writeJSON(w nethttp.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("writing response body", "error", err)
	}
}

// maxBodyBytes is more than twice the largest valid create request: a title of
// domain.MaxTitleLength characters is at most about 1,800 bytes even when every character
// is a JSON-escaped surrogate pair (12 bytes each). Keeping it small bounds what a client
// can make the server read.
const maxBodyBytes = 4 << 10

func decodeJSON(w nethttp.ResponseWriter, r *nethttp.Request, dst any) error {
	dec := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var tooLarge *nethttp.MaxBytesError
		if errors.As(err, &tooLarge) {
			return errBodyTooLarge
		}

		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return errBodyTimeout
		}

		return errBadBody
	}

	return nil
}

func withSafeHeaders(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

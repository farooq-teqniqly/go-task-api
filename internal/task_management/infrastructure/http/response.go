package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	nethttp "net/http"
)

func writeJSON(w nethttp.ResponseWriter, r *nethttp.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.WarnContext(r.Context(), "writing response body", "error", err)
	}
}

// maxBodyBytes is more than twice the largest valid create request: a title of
// domain.MaxTitleLength characters is at most about 1,800 bytes even when every character
// is a JSON-escaped surrogate pair (12 bytes each). Keeping it small bounds what a client
// can make the server read.
const maxBodyBytes = 4 << 10

// decodeJSON decodes a body that holds exactly one JSON value into dst. It reads the whole
// body first: a json.Decoder stops at the end of the first value, so on its own it would
// accept whatever follows and never apply the size limit or read timeout to it.
func decodeJSON(w nethttp.ResponseWriter, r *nethttp.Request, dst any) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	if !validText(body) {
		return errInvalidText
	}

	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errBadBody
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errBadBody
	}

	return nil
}

func readBody(w nethttp.ResponseWriter, r *nethttp.Request) ([]byte, error) {
	body, err := io.ReadAll(nethttp.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err == nil {
		return body, nil
	}

	var tooLarge *nethttp.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, errBodyTooLarge
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return nil, errBodyTimeout
	}

	// The server cancels the request context when a read from the connection fails, so this
	// is a client that went away rather than a malformed body. A read timeout cancels it
	// too, which is why that case is matched first.
	if ctxErr := r.Context().Err(); errors.Is(ctxErr, context.Canceled) {
		return nil, fmt.Errorf("reading request body: %w", ctxErr)
	}

	return nil, errBadBody
}

func withSafeHeaders(next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

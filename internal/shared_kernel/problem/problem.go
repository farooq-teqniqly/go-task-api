// Package problem writes RFC 9457 problem details responses, the one error format every
// context's HTTP adapter answers with.
package problem

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// InternalDetail is the detail of a 500: it tells the client nothing about what failed.
const InternalDetail = "an unexpected error occurred"

const (
	contentType = "application/problem+json"
	typeBlank   = "about:blank"
)

// details is an RFC 9457 problem details object. Type is always about:blank, so Title is
// the HTTP status phrase.
type details struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
}

// Write writes an RFC 9457 problem response with the given status and detail. The type is
// always about:blank, so the title is the standard phrase for the status (for example "Not
// Found" for 404), and the instance is the request path, still percent-encoded because RFC
// 9457 defines it as a URI reference.
//
// The order of the steps matters in Go, unlike in ASP.NET where the framework sequences
// them for you. A ResponseWriter sends the status line and headers the moment WriteHeader
// is called, or on the first Write if WriteHeader was not called. So the Content-Type
// header must be set first, then WriteHeader, then the body. A header set after that is
// silently ignored.
//
// It returns nothing. By the time the body is being encoded the status is already on the
// wire, so a failed write cannot be reported to the client or turned into a different
// response. The error is logged instead; it usually means the client disconnected.
func Write(w http.ResponseWriter, r *http.Request, status int, detail string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)

	body := details{
		Type:     typeBlank,
		Title:    http.StatusText(status),
		Status:   status,
		Detail:   detail,
		Instance: r.URL.EscapedPath(),
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.WarnContext(r.Context(), "writing problem body", "error", err)
	}
}

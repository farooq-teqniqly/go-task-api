package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const (
	problemContentType = "application/problem+json"
	problemTypeBlank   = "about:blank"
	internalDetail     = "an unexpected error occurred"
)

var (
	// errBadBody marks a request body that is not the JSON the endpoint expects.
	errBadBody = errors.New("request body must be a JSON object with a title")
	// errInvalidText marks a request body with text that decoding would rewrite.
	errInvalidText = errors.New("request body must be valid UTF-8 text")
	// errBodyTooLarge marks a request body over maxBodyBytes.
	errBodyTooLarge = errors.New("request body is too large")
	// errBodyTimeout marks a request body the client did not finish sending in time.
	errBodyTimeout = errors.New("timed out reading the request body")
)

// problem is an RFC 9457 problem details object. Type is always about:blank, so Title is
// the HTTP status phrase.
type problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
}

// problemRule maps one expected error to a response. The first rule an error matches wins.
type problemRule struct {
	target error
	status int
	detail string
}

var ownerProblemDetail = "a valid " + ownerHeader + " header is required"

var problemRules = []problemRule{
	{domain.ErrInvalidOwnerID, nethttp.StatusUnauthorized, ownerProblemDetail},
	{domain.ErrOwnerIDRequired, nethttp.StatusUnauthorized, ownerProblemDetail},
	{domain.ErrTaskNotFound, nethttp.StatusNotFound, domain.ErrTaskNotFound.Error()},
	{domain.ErrInvalidTaskID, nethttp.StatusBadRequest, domain.ErrInvalidTaskID.Error()},
	{errBadBody, nethttp.StatusBadRequest, errBadBody.Error()},
	{errInvalidText, nethttp.StatusBadRequest, errInvalidText.Error()},
	{errBodyTooLarge, nethttp.StatusRequestEntityTooLarge, errBodyTooLarge.Error()},
	{errBodyTimeout, nethttp.StatusRequestTimeout, errBodyTimeout.Error()},
	{domain.ErrTitleRequired, nethttp.StatusBadRequest, domain.ErrTitleRequired.Error()},
	{domain.ErrTitleTooLong, nethttp.StatusBadRequest, domain.ErrTitleTooLong.Error()},
	{domain.ErrTitleInvalid, nethttp.StatusBadRequest, domain.ErrTitleInvalid.Error()},
}

// writeProblem writes an RFC 9457 problem response with the given status and detail. The
// type is always about:blank, so the title is the standard phrase for the status (for
// example "Not Found" for 404), and the instance is the request path, still percent-encoded
// because RFC 9457 defines it as a URI reference.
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
func writeProblem(w nethttp.ResponseWriter, r *nethttp.Request, status int, detail string) {
	w.Header().Set("Content-Type", problemContentType)
	w.WriteHeader(status)

	body := problem{
		Type:     problemTypeBlank,
		Title:    nethttp.StatusText(status),
		Status:   status,
		Detail:   detail,
		Instance: r.URL.EscapedPath(),
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("writing problem body", "error", err)
	}
}

// fail writes the problem response for err. A cancelled request (the client went away) is
// not a server fault, so it is logged at Info and answered with 503, which no one is left to
// read. Any other error no rule matches is a server fault: it is logged and the client sees
// only a generic 500.
func fail(w nethttp.ResponseWriter, r *nethttp.Request, err error) {
	// Both must hold: a store that cancels its own work while the request is live is a fault.
	if errors.Is(err, context.Canceled) && errors.Is(r.Context().Err(), context.Canceled) {
		slog.Info("request cancelled", "method", r.Method, "path", r.URL.Path)
		writeProblem(w, r, nethttp.StatusServiceUnavailable, "the request was cancelled")
		return
	}

	for _, rule := range problemRules {
		if errors.Is(err, rule.target) {
			writeProblem(w, r, rule.status, rule.detail)
			return
		}
	}

	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeProblem(w, r, nethttp.StatusInternalServerError, internalDetail)
}

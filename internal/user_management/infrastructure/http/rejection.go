package http

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"strings"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

// Why a token was refused with a 401, as logged. These are fixed strings rather than the
// library's messages, so nothing taken from the token reaches the log.
const (
	reasonMissing       = "missing token"
	reasonMalformed     = "malformed token"
	reasonSignature     = "bad signature"
	reasonExpired       = "expired"
	reasonIssuer        = "wrong issuer"
	reasonAudience      = "wrong audience"
	reasonInvalidClaims = "invalid claims"
)

// maxCauseBytes bounds the logged cause of a failed key fetch, which holds the whole body
// of the key endpoint's response, such as a proxy's error page.
const maxCauseBytes = 500

// truncate cuts s to maxCauseBytes, saying that it did.
func truncate(s string) string {
	if len(s) <= maxCauseBytes {
		return s
	}
	// The cut can split a character, whose leftover bytes are dropped.
	return strings.ToValidUTF8(s[:maxCauseBytes], "") + " (truncated)"
}

// rejection is the response to a request that is not let through, and its log entry.
type rejection struct {
	status int
	detail string
	level  slog.Level
	attrs  []slog.Attr
}

func unauthorized(reason string) *rejection {
	return &rejection{
		status: nethttp.StatusUnauthorized,
		detail: "a valid bearer token is required",
		level:  slog.LevelInfo,
		attrs:  []slog.Attr{slog.String("reason", reason)},
	}
}

// unavailable answers a request whose token could not be checked. A client that went away
// ends the wait for the keys too, and that is not a fault of the issuer.
func unavailable(ctx context.Context, cause error) *rejection {
	level := slog.LevelError
	if errors.Is(ctx.Err(), context.Canceled) {
		level = slog.LevelInfo
	}

	return &rejection{
		status: nethttp.StatusServiceUnavailable,
		detail: "the token cannot be checked right now",
		level:  level,
		attrs:  []slog.Attr{slog.String("error", truncate(cause.Error()))},
	}
}

// forbidden refuses a genuine token that does not describe a usable user.
func forbidden(identity domain.Identity, detail string, cause error) *rejection {
	return &rejection{
		status: nethttp.StatusForbidden,
		detail: detail,
		level:  slog.LevelWarn,
		attrs:  []slog.Attr{slog.String("subject", identity.Subject()), slog.Any("error", cause)},
	}
}

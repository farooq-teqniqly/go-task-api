package http

import (
	nethttp "net/http"
	"strings"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

const (
	keyHeader      = "Idempotency-Key"
	replayedHeader = "Idempotent-Replayed"
)

// idempotencyKey returns the key that header carries, or the zero key if it has none.
func idempotencyKey(header nethttp.Header) (domain.IdempotencyKey, error) {
	values := header.Values(keyHeader)
	if len(values) == 0 {
		return domain.IdempotencyKey{}, nil
	}
	if len(values) > 1 {
		return domain.IdempotencyKey{}, errBadKeyHeader
	}

	text, ok := parseSFString(values[0])
	if !ok {
		return domain.IdempotencyKey{}, errBadKeyHeader
	}

	return domain.NewIdempotencyKey(text)
}

// parseSFString returns the text of an RFC 9651 sf-string that is the whole of value but for
// surrounding spaces: a quoted string in which only a quote and a backslash are escaped. It
// does not check that the text is printable ASCII, which domain.NewIdempotencyKey does.
func parseSFString(value string) (string, bool) {
	value = strings.Trim(value, " ")
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return "", false
	}

	inner := value[1 : len(value)-1]
	var text strings.Builder
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '"':
			return "", false
		case '\\':
			i++
			if i == len(inner) || (inner[i] != '"' && inner[i] != '\\') {
				return "", false
			}
		}
		text.WriteByte(inner[i])
	}

	return text.String(), true
}

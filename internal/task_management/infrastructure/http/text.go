package http

import (
	"strconv"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// validText reports whether a JSON body carries only text that survives decoding.
// encoding/json does not reject invalid UTF-8 or an unpaired surrogate escape; it silently
// puts U+FFFD in their place, so the raw bytes have to be checked first. The two checks are
// separate because an escape such as \ud800 is plain ASCII on the wire.
func validText(body []byte) bool {
	return utf8.Valid(body) && !hasLoneSurrogate(body)
}

func hasLoneSurrogate(body []byte) bool {
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' {
			continue
		}

		r, ok := escapedRune(body[i:])
		if !ok {
			i++ // skip the escaped byte, so that \\ud800 is not read as an escape
			continue
		}
		i += 5
		if !utf16.IsSurrogate(r) {
			continue
		}

		low, ok := escapedRune(body[i+1:])
		if !ok || utf16.DecodeRune(r, low) == unicode.ReplacementChar {
			return true
		}
		i += 6
	}

	return false
}

// escapedRune reads a \uXXXX escape at the start of b.
func escapedRune(b []byte) (rune, bool) {
	if len(b) < 6 || b[0] != '\\' || b[1] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(string(b[2:6]), 16, 16)

	return rune(n), err == nil
}

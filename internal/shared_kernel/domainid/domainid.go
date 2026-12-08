// Package domainid generates and parses prefixed, Crockford base32 domain identifiers of
// the form PREFIX-BODY, e.g. TASK-7K2QXM9PZT. It holds only the shared mechanics; each
// bounded context defines its own typed id on top of it.
package domainid

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
)

const (
	// PrefixLength is the number of uppercase ASCII letters in a prefix.
	PrefixLength = 4
	// BodyLength is the number of Crockford base32 characters after the dash.
	BodyLength = 10

	// alphabet is Crockford base32: digits and uppercase letters minus I, L, O, and U.
	// 32 symbols, so a random byte maps to one with b & 31 and no modulo bias.
	alphabet  = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	separator = '-'
	idLength  = PrefixLength + 1 + BodyLength
)

// ErrInvalidID is returned by Parse when a string is not a well-formed id for the prefix.
var ErrInvalidID = errors.New("invalid id")

// Prefix is a validated id prefix of exactly PrefixLength uppercase ASCII letters.
// Build one with MustPrefix, typically once in a package-level variable.
type Prefix struct{ value string }

// MustPrefix returns s as a Prefix. It panics if s is not exactly PrefixLength uppercase
// ASCII letters: a prefix is a constant chosen by the programmer, so a bad one is a bug
// that should fail at package load, not an error for callers to handle.
func MustPrefix(s string) Prefix {
	if len(s) != PrefixLength {
		panic(fmt.Sprintf("domainid: prefix %q must be %d uppercase ASCII letters", s, PrefixLength))
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			panic(fmt.Sprintf("domainid: prefix %q must be %d uppercase ASCII letters", s, PrefixLength))
		}
	}
	return Prefix{value: s}
}

// New returns a new random id with prefix p. It panics if p is the zero Prefix.
func New(p Prefix) string {
	p.mustBeSet()

	var random [BodyLength]byte
	// crypto/rand.Read never returns an error; it crashes the program if the OS random
	// source fails.
	_, _ = rand.Read(random[:])

	var b strings.Builder
	b.Grow(idLength)
	b.WriteString(p.value)
	b.WriteByte(separator)
	for _, r := range random {
		b.WriteByte(alphabet[r&31])
	}
	return b.String()
}

// Parse validates s as an id with prefix p and returns it in canonical form. Parsing is
// case-insensitive, and per Crockford the letter O reads as 0 and I or L read as 1, so ids
// survive being read aloud or retyped. It returns an error wrapping ErrInvalidID if s is
// not a well-formed id for p. It panics if p is the zero Prefix.
func Parse(s string, p Prefix) (string, error) {
	p.mustBeSet()

	// Messages describe the problem without echoing s: it is untrusted input of any length,
	// and a byte offset into multi-byte text would print as a garbled character.
	if len(s) != idLength {
		return "", fmt.Errorf("%w: must be %d characters, got %d bytes", ErrInvalidID, idLength, len(s))
	}
	if !strings.EqualFold(s[:PrefixLength], p.value) || s[PrefixLength] != separator {
		return "", fmt.Errorf("%w: must start with %s%c", ErrInvalidID, p.value, separator)
	}

	canonical := []byte(p.value + string(separator) + s[PrefixLength+1:])
	for i := PrefixLength + 1; i < len(canonical); i++ {
		c, ok := canonicalChar(canonical[i])
		if !ok {
			return "", fmt.Errorf("%w: invalid character at byte %d", ErrInvalidID, i)
		}
		canonical[i] = c
	}
	return string(canonical), nil
}

// canonicalChar maps an input character to its canonical Crockford symbol.
func canonicalChar(c byte) (byte, bool) {
	if c >= 'a' && c <= 'z' {
		c -= 'a' - 'A'
	}
	switch c {
	case 'O':
		return '0', true
	case 'I', 'L':
		return '1', true
	}
	if strings.IndexByte(alphabet, c) < 0 {
		return 0, false
	}
	return c, true
}

func (p Prefix) mustBeSet() {
	if p.value == "" {
		panic("domainid: zero Prefix; build one with MustPrefix")
	}
}

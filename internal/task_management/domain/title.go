package domain

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxTitleLength is the maximum number of characters (runes, not bytes) in a Title.
const MaxTitleLength = 150

var (
	// ErrTitleRequired is returned when a title is empty or whitespace only.
	ErrTitleRequired = errors.New("title is required")
	// ErrTitleTooLong is returned when a title exceeds MaxTitleLength characters.
	ErrTitleTooLong = errors.New("title is too long")
	// ErrTitleInvalid is returned when a title is not valid UTF-8 or contains a control
	// character such as a newline, tab, or NUL.
	ErrTitleInvalid = errors.New("title contains invalid characters")
)

// Title is a task's validated, whitespace-trimmed title. The zero value is not a valid
// title; check IsZero where a validated title is required.
type Title struct{ value string }

// NewTitle trims s and returns it as a Title. It returns ErrTitleRequired if nothing is
// left after trimming, ErrTitleInvalid if the rest is not valid UTF-8 or contains a
// control character, and ErrTitleTooLong if more than MaxTitleLength characters remain.
func NewTitle(s string) (Title, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Title{}, ErrTitleRequired
	}
	if !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return Title{}, ErrTitleInvalid
	}
	if utf8.RuneCountInString(s) > MaxTitleLength {
		return Title{}, ErrTitleTooLong
	}
	return Title{value: s}, nil
}

// String returns the title text.
func (t Title) String() string { return t.value }

// IsZero reports whether t is the zero value, i.e. was not built by NewTitle.
func (t Title) IsZero() bool { return t == Title{} }

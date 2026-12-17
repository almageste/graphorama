package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ErrInvalidText reports a text that contains an invisible control character.
var ErrInvalidText = errors.New("control character refused")

// CheckText refuses control characters (C0, DEL, C1) and writing direction commands (U+202A to
// U+202E, U+2066 to U+2069). Being invisible, they disguise a text on screen or in
// a terminal (escape sequences), and the null byte makes PostgreSQL fail. multiline allows line
// breaks and tabs, for a caption.
func CheckText(s string, multiline bool) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("invalid UTF-8: %w", ErrInvalidText)
	}
	for _, r := range s {
		if multiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if isForbiddenRune(r) {
			return fmt.Errorf("%U: %w", r, ErrInvalidText)
		}
	}
	return nil
}

// StripControls removes the characters that CheckText refuses (single-line text).
func StripControls(s string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || isForbiddenRune(r) {
			return -1
		}
		return r
	}, s)
}

func isForbiddenRune(r rune) bool {
	return r < 0x20 || (r >= 0x7F && r <= 0x9F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

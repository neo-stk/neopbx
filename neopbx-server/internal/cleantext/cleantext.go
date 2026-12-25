// Package cleantext makes text another machine sent fit for a text column.
// PostgreSQL refuses a value that is no valid UTF-8 or holds a zero byte,
// and with it the whole row.
package cleantext

import (
	"strings"
	"unicode/utf8"
)

// Cut is s without invalid UTF-8 and zero bytes, and at most max bytes of
// it, never a part of a character.
func Cut(s string, max int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

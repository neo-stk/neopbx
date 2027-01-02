// Package serversettings reads the server's general settings that live
// only in server_config: its name and the default formats of dates and
// numbers. The default language and the time zone are settings with an
// environment variable too (console/config); Settings › General saves all
// of them (console/routes/settings).
package serversettings

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// The server_config keys.
const (
	// KeyServerName is a name for this server, shown on the sign-in page
	// so people who use more than one tell them apart.
	KeyServerName = "server.name"
	// KeyDefaultFormats is the Formats locale of accounts that chose none,
	// "" for the one of the console language.
	KeyDefaultFormats = "formats.default"
	// KeyDefaultClock is the clock of accounts that chose none: "", 12h
	// or 24h.
	KeyDefaultClock = "formats.clock"
	// KeyDefaultLanguage and KeyTimeZone are the saved keys of
	// NEOPBX_DEFAULT_LANGUAGE and NEOPBX_TIMEZONE.
	KeyDefaultLanguage = "default_language"
	KeyTimeZone        = "timezone"
)

// MaxServerName is the longest server name, in characters.
const MaxServerName = 60

// FormatsLocales are the formats an account or the server may pick for
// dates and numbers.
var FormatsLocales = []string{
	"ar-SA", "cs-CZ", "da-DK", "de-AT", "de-CH", "de-DE", "en-AU", "en-GB", "en-US", "es-ES", "es-MX", "fi-FI",
	"fr-CH", "fr-FR", "hi-IN", "hu-HU", "id-ID", "it-IT", "ja-JP", "ko-KR", "nb-NO", "nl-NL", "pl-PL", "pt-BR",
	"pt-PT", "ro-RO", "sv-SE", "th-TH", "tr-TR", "uk-UA", "vi-VN", "zh-CN", "zh-TW",
}

// ValidFormats reports "" or one of FormatsLocales.
func ValidFormats(f string) bool { return f == "" || slices.Contains(FormatsLocales, f) }

// ValidClock reports "", 12h or 24h.
func ValidClock(c string) bool { return c == "" || c == "12h" || c == "24h" }

// ValidServerName reports a name of at most MaxServerName characters
// without control characters.
func ValidServerName(n string) bool {
	if len([]rune(n)) > MaxServerName {
		return false
	}
	return !strings.ContainsFunc(n, unicode.IsControl)
}

// General are the settings this package reads.
type General struct {
	ServerName     string
	DefaultFormats string
	DefaultClock   string
}

// Read reads them; a stored value that no longer reads counts as unset.
func Read(ctx context.Context, q store.Querier) (General, error) {
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?, ?)`, KeyServerName, KeyDefaultFormats, KeyDefaultClock)
	if err != nil {
		return General{}, fmt.Errorf("read the general settings: %w", err)
	}
	defer rows.Close()
	var g General
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return General{}, err
		}
		switch k {
		case KeyServerName:
			g.ServerName = v
		case KeyDefaultFormats:
			if ValidFormats(v) {
				g.DefaultFormats = v
			}
		case KeyDefaultClock:
			if ValidClock(v) {
				g.DefaultClock = v
			}
		}
	}
	return g, rows.Err()
}

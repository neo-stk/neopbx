package humanize

import (
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/serverzone"
)

// Account is what the server knows of the person a text is for.
type Account struct {
	// Language is the console language the text is in ("de", "zh-TW").
	Language string
	// TimeZone is the account's time zone, an IANA name. Empty, unknown
	// or "Local" is the server's time zone (NEOPBX_TIMEZONE).
	TimeZone string
	// Zone, when set, is the zone already loaded and wins over TimeZone.
	Zone *time.Location
	// AcceptLanguage is the Accept-Language header of the browser request
	// the text answers (a PDF download), empty for mails.
	AcceptLanguage string
	// Formats and Clock are the account's Formats ("auto" or a locale)
	// and Clock ("auto", "12h", "24h") preferences; empty is "auto".
	Formats, Clock string
}

// ForAccount is the reader of text for an account: mails, PDFs and other
// text the server writes for a person. Every reader of a person is made
// here, so a preference added to the account reaches all of them.
func ForAccount(a Account) Reader {
	zone := a.Zone
	if zone == nil {
		zone = AccountZone(a.TimeZone)
	}
	return New(Prefs{
		Language: a.Language, Formats: a.Formats, Clock: a.Clock,
		Zone: zone, AcceptLanguage: a.AcceptLanguage,
	})
}

// AccountZone is the zone of an account's times: its time zone when the
// server knows the name, else the server's time zone.
func AccountZone(name string) *time.Location {
	if strings.TrimSpace(name) != "" {
		if loc, err := serverzone.Load(name); err == nil {
			return loc
		}
	}
	return serverzone.Location()
}

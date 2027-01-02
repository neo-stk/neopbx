package humanize

import (
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/serverzone"
)

func TestForAccount(t *testing.T) {
	auckland, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(serverzone.Swap(auckland))
	at := time.Date(2026, 12, 2, 13, 3, 0, 0, time.UTC)
	for _, c := range []struct {
		account        Account
		locale, zone   string
		dateTime, date string
	}{
		{Account{Language: "de", TimeZone: "Europe/Berlin"}, "de-DE", "Europe/Berlin", "02.12.2026, 14:03", "02.12.2026"},
		// no zone, an unknown one or the process's: the server's
		{Account{Language: "en"}, "en-GB", "Pacific/Auckland", "3 Dec 2026, 02:03", "3 Dec 2026"},
		{Account{Language: "en", TimeZone: "Mars/Olympus"}, "en-GB", "Pacific/Auckland", "3 Dec 2026, 02:03", "3 Dec 2026"},
		{Account{Language: "en", TimeZone: "Local"}, "en-GB", "Pacific/Auckland", "3 Dec 2026, 02:03", "3 Dec 2026"},
		// a browser request: its first region decides
		{Account{Language: "en", TimeZone: "America/New_York", AcceptLanguage: "en-US,en;q=0.8"}, "en-US", "America/New_York", "Dec 2, 2026, 8:03\u202fAM", "Dec 2, 2026"},
		// set preferences win
		{Account{Language: "en", TimeZone: "UTC", AcceptLanguage: "en-US", Formats: "de-CH", Clock: "12h"}, "de-CH", "UTC", "02.12.2026, 1:03 PM", "02.12.2026"},
	} {
		r := ForAccount(c.account)
		if r.Locale() != c.locale || r.Zone().String() != c.zone {
			t.Errorf("%+v: %s in %s, want %s in %s", c.account, r.Locale(), r.Zone(), c.locale, c.zone)
		}
		if got := r.Date(at); got != c.date {
			t.Errorf("%+v: Date %q, want %q", c.account, got, c.date)
		}
		if c.account.Clock == "" {
			if got := r.DateTime(at); got != c.dateTime {
				t.Errorf("%+v: DateTime %q, want %q", c.account, got, c.dateTime)
			}
		}
	}
}

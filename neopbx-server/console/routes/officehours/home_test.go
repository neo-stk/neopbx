package officehours

import (
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// New office hours take the nationwide public holidays of the server's
// country, and the holiday sets name that country for the console.
func TestNewOfficeHoursTakeTheServersHolidays(t *testing.T) {
	db := storetest.Migrated(t)
	h := &handlers{d: &kit.Deps{Store: db}}
	r := httptest.NewRequest("GET", "/api/holiday-sets", nil)
	if got := h.homeSets(r); !slices.Equal(got, []string{"de"}) || h.homeCountry(r) != "DE" {
		t.Fatalf("a new server: %v %s", got, h.homeCountry(r))
	}
	for country, want := range map[string]string{"AT": "at", "GB": "gb", "PL": "pl"} {
		if err := db.SetConfig(r.Context(), calling.KeyCountry, country); err != nil {
			t.Fatal(err)
		}
		if got := h.homeSets(r); !slices.Equal(got, []string{want}) || h.homeCountry(r) != country {
			t.Errorf("%s: %v %s", country, got, h.homeCountry(r))
		}
	}
}

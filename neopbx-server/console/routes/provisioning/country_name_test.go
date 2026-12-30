package provisioning

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Every language of the console has a name of its own for every country a
// server can be in; what is no country stays as it is.
func TestEveryLanguageNamesEveryCountry(t *testing.T) {
	files, err := static.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	if err := bundle.Load(); err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{"de": "Tschechien", "da": "Tjekkiet", "nb": "Tsjekkia", "xx": "Czechia"} {
		if got := countryName(lang, "CZ"); got != want {
			t.Errorf("Czechia in %s is %q, want %q", lang, got, want)
		}
	}
	for _, x := range bundle.Loaded() {
		l := x.Code
		if got := countryName(l, "XY"); got != "XY" {
			t.Errorf("%s: no country is %q", l, got)
		}
		for _, code := range numbering.Countries() {
			if got := countryName(l, code); got == code {
				t.Errorf("%s has no name for %s", l, code)
			}
		}
	}
}

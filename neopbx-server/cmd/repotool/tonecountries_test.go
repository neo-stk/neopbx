package main

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// The console offers the countries a vendor has tones for as a phone's
// tone country (TONE_COUNTRIES in web-ui/src/lib/phones/phones.ts).
func TestTheConsoleOffersEveryCountryWithTones(t *testing.T) {
	c, err := provisioning.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, v := range c.Vendors() {
		for country := range v.Maps["tones"] {
			found[country] = true
		}
	}
	raw, err := os.ReadFile("../../../web-ui/src/lib/phones/phones.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`TONE_COUNTRIES[^']*'([A-Z ]+)'`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("phones.ts has no TONE_COUNTRIES")
	}
	if got, want := strings.Fields(string(m[1])), slices.Sorted(maps.Keys(found)); !slices.Equal(got, want) {
		t.Errorf("the console offers %v, the vendors have tones for %v", got, want)
	}
}

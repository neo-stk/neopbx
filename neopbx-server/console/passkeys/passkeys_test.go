package passkeys_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/passkeys"
)

func TestRelyingPartyNeedsAHostNameAndHTTPS(t *testing.T) {
	cases := []struct {
		origin, configured string
		id                 string
	}{
		{"https://pbx.fernhill-it.example", "", "pbx.fernhill-it.example"},
		{"https://PBX.Fernhill-IT.example:8443", "", "pbx.fernhill-it.example"},
		{"http://localhost:3376", "", "localhost"},
		{"http://pbx.localhost", "", "pbx.localhost"},
		{"https://pbx.fernhill-it.example", "https://pbx.fernhill-it.example", "pbx.fernhill-it.example"},
		{"http://pbx.fernhill-it.example", "", ""},
		{"https://192.0.2.10", "", ""},
		{"https://[2001:db8::1]", "", ""},
		{"https://other.fernhill-it.example", "https://pbx.fernhill-it.example", ""},
		{"ftp://pbx.fernhill-it.example", "", ""},
	}
	for _, c := range cases {
		rp, err := passkeys.RelyingParty(c.origin, c.configured, "")
		if c.id == "" {
			if !errors.Is(err, passkeys.ErrUnavailable) {
				t.Errorf("%s (%s): %+v %v, want unavailable", c.origin, c.configured, rp, err)
			}
			continue
		}
		if err != nil || rp.ID != c.id || rp.Name != "NeoPBX" || rp.Origin != strings.ToLower(c.origin) {
			t.Errorf("%s: %+v %v", c.origin, rp, err)
		}
	}
}

func TestPasskeyNamesAreOneShortLine(t *testing.T) {
	if n, err := passkeys.CleanName("  Laptop  "); err != nil || n != "Laptop" {
		t.Fatalf("%q %v", n, err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", passkeys.MaxNameLength+1), "line\nbreak", "tab\there"} {
		if _, err := passkeys.CleanName(bad); !errors.Is(err, passkeys.ErrBadName) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

package engine

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

func TestHeaderNumberReadsSIPAndTelURIs(t *testing.T) {
	for in, want := range map[string]string{
		"<sip:+493023125001@carrier-a.example>;tag=1":           "+493023125001",
		"<SIPS:03023125001@carrier-a.example;user=phone>":       "03023125001",
		"<tel:+493023125001>":                                   "+493023125001",
		"<tel:+49-30-23125001;phone-context=carrier-a.example>": "+493023125001",
		"\"Office\" <TEL:+49.30.(23125001)>":                    "+493023125001",
		"tel:417;phone-context=+49-30-23125":                    "+493023125417",
		"<tel:417;phone-context=carrier-a.example>":             "417",
		"150": "150",
		// A display name names no number.
		"\"tel:+493023125999 x\" <tel:+493023125001>":                       "+493023125001",
		"\"sip:03023125999@ \\\" <\" <sip:+493023125001@carrier-a.example>": "+493023125001",
		// Only digits join a global prefix, and only a prefix of digits.
		"<tel:4*1#7;phone-context=+493023125>": "4*1#7",
		"<tel:417;phone-context=+49 30>":       "417",
	} {
		if got := headerNumber(in); got != want {
			t.Errorf("headerNumber(%q) = %q, want %q", in, got, want)
		}
	}
}

// A provider that names the called party with a tel URI (RFC 3455) on a
// call to the registered contact reaches the DID, not the To fallback.
func TestACallToTheContactReadsATelURIInPCalledPartyID(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, map[string]string{
		"To":                "<sip:150@carrier-a.example>",
		"P-Called-Party-ID": "<tel:+49-30-23125001;phone-context=carrier-a.example>",
	})
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("the DID in the tel URI does not ring Alice")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.DID != "+493023125001" {
		t.Fatalf("record %+v", rec)
	}
	if got := h.eng.CalledPlaces("1"); len(got) != 1 || got[0].Used != PlaceCalledParty || got[0].CalledParty != "+493023125001" {
		t.Fatalf("places %+v", got)
	}
	h.assertClean()
}

// FuzzHeaderNumber: whatever a header holds, headerNumber does not panic,
// returns no more than the header held, and builds a number only from
// digits: what is not in the header as it came is all digits.
func FuzzHeaderNumber(f *testing.F) {
	for _, s := range []string{"<tel:417;phone-context=+49-30-23125>", "\"x\" <sip:150@a>", "tel:+49.30.(23125001)", "\"\\", "<", "tel:;phone-context=+1", "<tel:4*1#7;phone-context=+4930>"} {
		f.Add(s)
	}
	plain := strings.NewReplacer("-", "", ".", "", "(", "", ")", "")
	f.Fuzz(func(t *testing.T, v string) {
		n := headerNumber(v)
		if len(n) > len(v) {
			t.Fatalf("headerNumber(%q) = %q is longer than the header", v, n)
		}
		if !strings.Contains(v, n) && !strings.Contains(plain.Replace(v), n) && !digitsOnly(n) {
			t.Fatalf("headerNumber(%q) = %q built a number from more than digits", v, n)
		}
	})
}

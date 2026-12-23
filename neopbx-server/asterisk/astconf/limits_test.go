package astconf

import (
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// passesAsEmergency reads a dialled number as the Asterisk module does
// (is_emergency in docker/asterisk/res_pjsip_neopbx_limits.c): it keeps the
// digits, and lets the call through when they end in one of the endings, at
// the end or before any character that is no digit.
func passesAsEmergency(endings []string, dialled string) bool {
	ends := func(d string) bool {
		return slices.ContainsFunc(endings, func(e string) bool { return strings.HasSuffix(d, e) })
	}
	digits := ""
	for i := 0; i < len(dialled); i++ {
		if c := dialled[i]; c >= '0' && c <= '9' {
			digits += string(c)
		} else if digits != "" && ends(digits) {
			return true
		}
	}
	return ends(digits)
}

// TestEveryWayToDialAnEmergencyNumberPassesTheRequestLimit: whatever the
// engine and the failsafe read as an emergency number, the limit of SIP
// requests lets through, in every country, behind every outside line and
// in every way of writing it.
func TestEveryWayToDialAnEmergencyNumberPassesTheRequestLimit(t *testing.T) {
	lines := []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8", Prepend: "1"}, {Prefix: "7", Prepend: "030"}, {Digits: 2, Prepend: "11"}}
	for _, country := range numbering.Countries() {
		plan, err := numbering.Get(country)
		if err != nil {
			t.Fatal(err)
		}
		endings := emergencyEndings(Emergency{Countries: []string{country}, OutsideLines: lines})
		if len(plan.EmergencyPlan.Numbers) > 0 && len(endings) == 0 {
			t.Fatalf("%s: no endings", country)
		}
		read := numbering.EmergencyReadingOf([]*numbering.Plan{plan}, lines)
		tried := 0
		check := func(dialled string) {
			if _, ok := read(dialled); ok {
				tried++
				if !passesAsEmergency(endings, dialled) {
					t.Errorf("%s: %q is an emergency number and would be limited; endings %v", country, dialled, endings)
				}
			}
		}
		codes := append([]string{""}, numbering.PresentationCodesOf([]*numbering.Plan{plan})...)
		for form := range plan.EmergencyForms() {
			for _, code := range codes {
				for _, pre := range []string{"", "9", "8", "7", "42"} {
					for cut := 0; cut < len(form); cut++ {
						n := code + pre + form[cut:]
						check(n)
						check(n + "#")
						check(n + ";phone-context=+49")
						check(n + "x5")
						check(strings.Join(strings.Split(n, ""), "-"))
					}
				}
			}
		}
		if len(plan.EmergencyPlan.Numbers) > 0 && tried == 0 {
			t.Errorf("%s: nothing was tried", country)
		}
	}
	endings := emergencyEndings(Emergency{Countries: []string{"DE"}, Numbers: []string{"19222"}})
	for _, n := range []string{"201", "03023125110112000", "1120", ""} {
		if passesAsEmergency(endings, n) {
			t.Errorf("%q passes as an emergency number; endings %v", n, endings)
		}
	}
}

func TestLimitsConfWithoutLimitsNamesNobody(t *testing.T) {
	cfg := sampleConfig()
	cfg.RequestLimit.AddressPerSecond, cfg.RequestLimit.PhonePerSecond = 0, 0
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(files[FileLimits]); strings.Contains(s, "[exempt]") || !strings.Contains(s, "address_per_second = 0") {
		t.Errorf("%s:\n%s", FileLimits, s)
	}
	cfg.RequestLimit.Exempt = []string{"sip.example.net"}
	if _, err := Render(cfg); err == nil {
		t.Error("a host name passed as a network")
	}
}

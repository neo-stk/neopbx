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

// passesFromBlocked reads a dialled number as the Asterisk module does for a
// blocked address (is_only_emergency in res_pjsip_neopbx_limits.c): after up to
// three codes the whole number is one of the list, an X any digit.
func passesFromBlocked(numbers map[string]bool, digits []int, codes []string, dialled string) bool {
	key, ok := numbering.EmergencyKey(dialled)
	if !ok {
		return false
	}
	var read func(k string, left int) bool
	read = func(k string, left int) bool {
		for _, n := range digits {
			// The forms behind an outside line: one character of prefix, then Xs
			if len(k) > n+1 && strings.Trim(k[1:n+1], "0123456789") == "" && numbers[k[:1]+strings.Repeat("X", n)+k[n+1:]] {
				return true
			}
		}
		return numbers[k] || left > 0 && slices.ContainsFunc(codes, func(c string) bool {
			rest, ok := strings.CutPrefix(k, c)
			return ok && rest != "" && read(rest, left-1)
		})
	}
	return read(key, 3)
}

// TestTheNumbersForBlockedAddressesAreTheEmergencyNumbersAlone: in every
// country and behind outside lines the module lets through what the engine and
// the failsafe read as an emergency number, and nothing else.
func TestTheNumbersForBlockedAddressesAreTheEmergencyNumbersAlone(t *testing.T) {
	lines := []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8", Prepend: "1"}, {Prefix: "7", Prepend: "030"}, {Prefix: "6", Digits: 2, Prepend: "11"}}
	for _, country := range numbering.Countries() {
		plan, err := numbering.Get(country)
		if err != nil {
			t.Fatal(err)
		}
		list, codes := emergencyDialled(Emergency{Countries: []string{country}, OutsideLines: lines})
		numbers := map[string]bool{}
		for _, n := range list {
			numbers[n] = true
		}
		read := numbering.EmergencyReadingOf([]*numbering.Plan{plan}, lines)
		tried := 0
		for form := range plan.EmergencyForms() {
			// How many codes a form has itself
			own := 0
			if slices.ContainsFunc(codes, func(c string) bool { return len(form) > len(c) && strings.HasPrefix(form, c) }) {
				own = 1
			}
			for _, code := range append([]string{"", codes[0] + codes[len(codes)-1], codes[len(codes)-1] + codes[0], codes[0] + codes[0]}, codes...) {
				for _, pre := range []string{"", "9", "8", "7", "642", "42", "0"} {
					for cut := range len(form) {
						for _, n := range []string{code + pre + form[cut:], pre + code + form[cut:], code + pre + form[cut:] + "0"} {
							_, want := read(n)
							got := passesFromBlocked(numbers, []int{2}, codes, n)
							if want {
								tried++
							}
							// Behind an outside line two codes are read, the form's own included
							three := own == 1 && code != "" && !slices.Contains(codes, code)
							if got && !want || want && !got && (strings.HasPrefix(n, code+pre) || !three) {
								t.Fatalf("%s: %q passes %v, is an emergency number %v", country, n, got, want)
							}
						}
					}
				}
			}
		}
		if len(plan.EmergencyPlan.Numbers) > 0 && tried == 0 {
			t.Errorf("%s: nothing was tried", country)
		}
	}
}

// TestTheAddressListGoesToTheModuleOnlyWhenItReadsIt: the section is there
// also without limits and with nothing blocked, names IPv4 networks in IPv4
// form, and tells the engine where a device's call came from; without it the
// files are as before.
func TestTheAddressListGoesToTheModuleOnlyWhenItReadsIt(t *testing.T) {
	cfg := sampleConfig()
	render := func() (limits, extensions string) {
		t.Helper()
		files, err := Render(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return string(files[FileLimits]), string(files[FileExtensions])
	}
	if l, x := render(); HoldsBlocked([]byte(l)) || strings.Contains(x, "remote_addr") {
		t.Error("the list is there without being asked for")
	}
	cfg.RequestLimit.AddressPerSecond, cfg.RequestLimit.PhonePerSecond = 0, 0
	cfg.Blocked = &Blocked{}
	if l, x := render(); !HoldsBlocked([]byte(l)) || !strings.Contains(l, "\nnumber = 112\n") || strings.Contains(l, "network =") ||
		!strings.Contains(x, "Stasis(neopbx,device,${CHANNEL(pjsip,remote_addr)})") || strings.Contains(x, "Stasis(neopbx,trunk,") {
		t.Errorf("an empty list:\n%s", l)
	}
	cfg.Blocked = &Blocked{Networks: []string{"::ffff:203.0.113.0/120", "2001:db8::/32", "198.51.100.7/32"}, Except: []string{"::ffff:203.0.113.9/128"}}
	l, _ := render()
	for _, want := range []string{"\nnetwork = 203.0.113.0/24\n", "\nnetwork = 2001:db8::/32\n", "\nnetwork = 198.51.100.7/32\n", "\nexcept = 203.0.113.9/32\n"} {
		if !strings.Contains(l, want) {
			t.Errorf("no %q in\n%s", strings.TrimSpace(want), l)
		}
	}
	cfg.Blocked.Networks = []string{"127.0.0.0/16"}
	if _, err := Render(cfg); err == nil {
		t.Error("the server's own address is blocked")
	}
}

// The list stays under its limit: where two codes behind an outside line would
// take it above that, it has one there.
func TestTheListHoldsOneCodeBehindALineWhereTwoWouldMakeItTooLong(t *testing.T) {
	lines := []numbering.OutsideLine{{Prefix: "9"}, {Prefix: "8"}, {Prefix: "7"}, {Prefix: "6"}, {Prefix: "0"}}
	for _, tc := range []struct {
		name      string
		countries []string
		lines     []numbering.OutsideLine
		two       bool
	}{
		{"Germany with five lines", []string{"DE"}, lines, true},
		{"every country with one line", numbering.Countries(), lines[:1], true},
		{"every country with five lines", numbering.Countries(), lines, false},
	} {
		numbers, _ := emergencyDialled(Emergency{Countries: tc.countries, OutsideLines: tc.lines})
		if len(numbers) > maxDialled {
			t.Errorf("%s: %d numbers", tc.name, len(numbers))
		}
		if !slices.Contains(numbers, "9112") || !slices.Contains(numbers, "9#31#112") {
			t.Errorf("%s: 112 behind the line or a code behind it is missing", tc.name)
		}
		if got := slices.Contains(numbers, "9#31#*31#112"); got != tc.two {
			t.Errorf("%s: two codes behind the line %v, want %v", tc.name, got, tc.two)
		}
	}
}

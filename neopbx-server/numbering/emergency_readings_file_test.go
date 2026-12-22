package numbering

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// emergencyReadingsFile is how the server reads dialled strings as
// emergency numbers, for the clients' tests to read: each country's forms
// with what phones, links and people add after them (a run of # as the
// send key, tones after a comma, colon, p, w, x or "ext", URI parameters,
// separators), any number of codes that hide or show the caller's number
// before them, and strings that only look like one, each with the number
// the server sends, or "" when it is no emergency number. The phone and desktop app
// and the browser extension check that they read every string the same
// way, so none of them can drift from the server (P157b).
const emergencyReadingsFile = "testdata/emergency_readings.json"

// readingEndings are what follows a form in the strings the file holds.
var readingEndings = []string{
	"", "#", "##", "###", strings.Repeat("#", 20), " #", " # #",
	",1", ",,5", ",5#", "x5", "X", "x", ":1", ";user=phone", "#;user=phone", "##,1", "#x5",
	// A phone's pause and wait, an extension written down (P158)
	"p4", "P", "pp1", "w5", "W", "pw1", "#p4", " ext 5", "ext5", "EXT5", "Ext. 5",
	// A word after the number: the number ends at its w or p (P158c (3))
	"west", " Polizei",
	// A code after the number is none: the codes come before it
	"#31#", "*31#", "3651",
	// Something that is no separator, a digit too many
	"a", "0", " 5",
}

// readingStarts are put before a form: they make it no emergency number.
var readingStarts = []string{"x", "##", "a", "ext", "p"}

// readingCodes are codes that hide or show the caller's number, put before
// a form: any number of them leave it an emergency number (P158).
var readingCodes = []string{"#31#*31#", "#31##31#", "*31#*31#*31#"}

func emergencyReadingsJSON(t *testing.T) []byte {
	t.Helper()
	all := map[string]map[string]string{}
	for _, c := range Countries() {
		p, err := Get(c)
		if err != nil {
			t.Fatal(err)
		}
		forms := p.EmergencyForms()
		read := map[string]string{}
		add := func(s string) {
			n, _ := p.Emergency(s)
			read[s] = n
		}
		// The country's own prefixes; people write "(0)" also where there is
		// no national prefix
		ip, np := p.InternationalPrefix, p.NationalPrefix
		if np == "" {
			np = "0"
		}
		for _, n := range p.EmergencyPlan.Numbers {
			var bases []string
			for _, f := range []string{n, "0" + n, "+" + p.CountryCode + n, ip + p.CountryCode + n, "+" + p.CountryCode + np + n,
				"#31#" + n, "*31#" + n, "#31#+" + p.CountryCode + n, "#31#0" + n} {
				if forms[f] == n {
					bases = append(bases, f)
				}
			}
			for _, pre := range p.AnonymousPrefixes {
				if f := pre + n; forms[f] == n {
					bases = append(bases, f)
				}
			}
			for _, b := range bases {
				for _, e := range readingEndings {
					add(b + e)
				}
			}
			// Written as people and links write them
			add("+" + p.CountryCode + " (" + np + ") " + n + " #")
			add(ip + " " + p.CountryCode + "-" + n + "##")
			add("+" + p.CountryCode + " " + n + "#,1")
			for _, s := range readingStarts {
				add(s + n)
				add(s + n + "#")
			}
			for _, c := range readingCodes {
				add(c + n)
				add(c + n + "#")
				add(c + n + "p1")
			}
			for _, pre := range p.AnonymousPrefixes {
				add(pre + "#31#" + n)
				add("#31#" + pre + n)
			}
			// A ? before the number: the server refuses it, the phone app
			// reads it (P158d (5))
			add("?" + n)
			// *67 before it, and the dashes and spaces text carries
			// (P158c (4), #1916)
			add("*67" + n)
			add("#31#*67" + n)
			add("*82" + n)
			add(strings.Join(strings.Split(n, ""), "\u2013"))
			add("\u2212" + n)
			add(n + "\u2009")
			// Every one of them inside the number, so each reader must know all of them
			for _, sep := range TypographicSeparators {
				add(n[:1] + sep + n[1:])
			}
			// A Dutch landline's *31* is a code on a Dutch server only (#2687)
			add("*31*" + n)
			add("*31*" + n + "#")
			add("#31#*31*" + n)
			add("*31*0" + n)
			add("*31*" + n[:len(n)-1])
			// France's 3651 is a code on a French server only
			add("3651" + n)
			add("#31#3651" + n)
			if len(n) > 2 {
				add(n[:2] + "#" + n[2:])
				add(n[:2] + "##" + n[2:] + "#")
			}
		}
		all[c] = read
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// The file holds what the server reads today. NEOPBX_UPDATE_FORMS=1 writes
// it anew after a change to a plan or to how numbers are read.
func TestEmergencyReadingsFileIsCurrent(t *testing.T) {
	want := emergencyReadingsJSON(t)
	if os.Getenv("NEOPBX_UPDATE_FORMS") == "1" {
		if err := os.WriteFile(emergencyReadingsFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(emergencyReadingsFile)
	if err != nil {
		t.Fatalf("%v; write it with NEOPBX_UPDATE_FORMS=1 go test ./numbering -run TestEmergencyReadingsFileIsCurrent", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: write it with NEOPBX_UPDATE_FORMS=1 go test ./numbering -run TestEmergencyReadingsFileIsCurrent", emergencyReadingsFile)
	}
}

// The file holds the cases the clients must get right: the send key, the
// endings and the lookalikes.
func TestEmergencyReadingsHoldTheHardCases(t *testing.T) {
	var all map[string]map[string]string
	if err := json.Unmarshal(emergencyReadingsJSON(t), &all); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"*31*112": "112", "*31*112#": "112", "#31#*31*112": "112", "*31*0112": "112", "*31*11": ""} {
		if got, ok := all["NL"][in]; !ok || got != want {
			t.Errorf("NL %q: %q (in the file: %v), want %q", in, got, ok, want)
		}
		if got := all["DE"][in]; got != "" {
			t.Errorf("DE %q: %q, want none", in, got)
		}
	}
	de := all["DE"]
	for in, want := range map[string]string{
		"112#": "112", "112##": "112", "112" + strings.Repeat("#", 20): "112", "#31#112##": "112", "112,1": "112",
		"112:1": "112", "112x5": "112", "112;user=phone": "112", "+49 (0) 112 #": "112",
		"112p4": "112", "112w5": "112", "112 ext 5": "112", "112Ext. 5": "112", "#31#*31#112": "112",
		"*31#*31#*31#112#": "112", "110west": "110", "112 Polizei": "112",
		"*67112": "112", "#31#*67112": "112", "1\u20131\u20132": "112", "\u2212112": "112", "*82112": "",
		"112#31#": "", "112*31#": "", "1123651": "", "3651112": "", "#31#3651112": "",
		"11##2#": "", "##112": "", "x112": "", "ext112": "", "112a": "", "1120": "",
	} {
		if got, ok := de[in]; !ok || got != want {
			t.Errorf("DE %q: %q (in the file: %v), want %q", in, got, ok, want)
		}
	}
}

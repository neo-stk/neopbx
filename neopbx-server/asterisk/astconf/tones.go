package astconf

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// toneZonesJSON holds the call progress tones (dial tone, busy, ringing) of
// each tone zone, as Asterisk's indications.conf names them. The values are
// the ones in Asterisk's indications.conf.sample, which follow the ITU's
// list of national tones; Ireland, Liechtenstein and Luxembourg, which the
// sample lacks, come from that list itself (annex to ITU Operational Bulletin 955, 2010,
// https://www.itu.int/dms_pub/itu-t/opb/sp/T-SP-E.180-2010-PDF-E.pdf).
// The list has no congestion tone for Ireland, so its busy tone stands in,
// and several tones for Liechtenstein, of which one is taken.
// Adding a country is a data change.
//
//go:embed tone_zones.json
var toneZonesJSON []byte

var toneZones = mustParseToneZones(toneZonesJSON)

// toneKeys are the indications.conf options of a zone, in the order they
// are written.
var toneKeys = []string{
	"description", "ringcadence", "dial", "busy", "ring", "congestion",
	"callwaiting", "dialrecall", "record", "info", "stutter",
}

var (
	reToneZone  = regexp.MustCompile(`^[a-z]{2}$`)
	reToneValue = regexp.MustCompile(`^[0-9!+*/,]{1,400}$`)
	reToneDesc  = regexp.MustCompile(`^[A-Za-z ]{1,40}$`)
)

func mustParseToneZones(b []byte) map[string]map[string]string {
	m, err := parseToneZones(b)
	if err != nil {
		panic(err)
	}
	return m
}

func parseToneZones(b []byte) (map[string]map[string]string, error) {
	var m map[string]map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("tone zones: %w", err)
	}
	known := map[string]bool{}
	for _, k := range toneKeys {
		known[k] = true
	}
	for zone, tones := range m {
		if !reToneZone.MatchString(zone) {
			return nil, fmt.Errorf("tone zones: %q is not a zone name", zone)
		}
		for _, need := range []string{"description", "ringcadence", "dial", "busy", "ring", "congestion"} {
			if tones[need] == "" {
				return nil, fmt.Errorf("tone zones: %s has no %s", zone, need)
			}
		}
		for k, v := range tones {
			switch {
			case !known[k]:
				return nil, fmt.Errorf("tone zones: %s: unknown tone %q", zone, k)
			case k == "description" && !reToneDesc.MatchString(v):
				return nil, fmt.Errorf("tone zones: %s: bad description", zone)
			case k != "description" && !reToneValue.MatchString(v):
				return nil, fmt.Errorf("tone zones: %s: bad %s", zone, k)
			}
		}
	}
	return m, nil
}

// ToneZone is a tone zone as the console shows it.
type ToneZone struct {
	Zone        string
	Description string
	// Dial and Ring are the dial tone and the ringing tone callers hear,
	// in indications.conf's form ("425/1000,0/4000": 425 Hz for a
	// second, then four seconds of silence).
	Dial string
	Ring string
	Busy string
}

// ToneZoneInfo returns a zone's description and main tones.
func ToneZoneInfo(zone string) (ToneZone, bool) {
	t, ok := toneZones[zone]
	if !ok {
		return ToneZone{}, false
	}
	return ToneZone{Zone: zone, Description: t["description"], Dial: t["dial"], Ring: t["ring"], Busy: t["busy"]}, true
}

// ToneZoneForCountry returns the tone zone of a country (ISO 3166-1
// alpha-2, "DE"), "" when NeoPBX knows none. Asterisk names the United
// Kingdom's zone "uk".
func ToneZoneForCountry(country string) string {
	z := strings.ToLower(country)
	if z == "gb" {
		z = "uk"
	}
	if _, ok := toneZones[z]; !ok {
		return ""
	}
	return z
}

// ToneZones returns the tone zones NeoPBX knows, sorted.
func ToneZones() []string {
	out := make([]string, 0, len(toneZones))
	for z := range toneZones {
		out = append(out, z)
	}
	sort.Strings(out)
	return out
}

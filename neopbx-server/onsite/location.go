// Package onsite is what the server knows about the place an emergency call
// comes from: the address, floor and room of the main office, of each site and
// of single phones, and who on site is told about such a call. 47 CFR 9.16
// asks for both in the United States (docs/calling.md, Emergency calls).
package onsite

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Location is a dispatchable location: a street address, and where in the
// building.
type Location struct {
	HouseNumber string `json:"house_number"`
	Street      string `json:"street"`
	City        string `json:"city"`
	// State is the state or province, in the United States its two letters.
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	// Country is ISO 3166-1 alpha-2.
	Country string `json:"country"`
	Floor   string `json:"floor"`
	Room    string `json:"room"`
}

// maxField is the longest a part of an address may be, in characters.
const maxField = 80

var (
	countryRE = regexp.MustCompile(`^[A-Z]{2}$`)
	usStateRE = regexp.MustCompile(`^[A-Z]{2}$`)
	usZIPRE   = regexp.MustCompile(`^\d{5}(-\d{4})?$`)
)

// Problem names the part of a location that does not check.
type Problem struct{ Field string }

func (p *Problem) Error() string { return "onsite: " + p.Field + " does not check" }

func (l *Location) fields() []struct {
	name  string
	value *string
} {
	return []struct {
		name  string
		value *string
	}{
		{"house_number", &l.HouseNumber}, {"street", &l.Street}, {"city", &l.City}, {"state", &l.State},
		{"postal_code", &l.PostalCode}, {"country", &l.Country}, {"floor", &l.Floor}, {"room", &l.Room},
	}
}

// HasAddress reports whether the location says a street address, not only a
// floor or a room.
func (l Location) HasAddress() bool { return l.Street != "" }

// Empty reports a location that says nothing.
func (l Location) Empty() bool { return l == Location{} }

// Clean trims the parts and checks them. A floor and a room stand alone only
// where the address comes from elsewhere (a phone at a site), so refines says
// whether they may.
func (l *Location) Clean(refines bool) error {
	for _, f := range l.fields() {
		*f.value = strings.TrimSpace(*f.value)
		if utf8.RuneCountInString(*f.value) > maxField || strings.ContainsFunc(*f.value, unicode.IsControl) {
			return &Problem{f.name}
		}
	}
	l.Country, l.State = strings.ToUpper(l.Country), strings.TrimSpace(l.State)
	if l.Empty() {
		return nil
	}
	if refines && (*l == Location{Floor: l.Floor, Room: l.Room}) {
		return nil
	}
	switch {
	case l.Street == "":
		return &Problem{"street"}
	case l.City == "":
		return &Problem{"city"}
	case !countryRE.MatchString(l.Country):
		return &Problem{"country"}
	}
	if l.Country == "US" {
		l.State = strings.ToUpper(l.State)
		if !usStateRE.MatchString(l.State) {
			return &Problem{"state"}
		}
		if !usZIPRE.MatchString(l.PostalCode) {
			return &Problem{"postal_code"}
		}
	}
	return nil
}

// At is where a phone is: its own location when that has an address, else its
// floor and room in the place it is at. The place's own floor and room count
// only for a phone that names neither, since a phone in another room is not on
// the place's floor for sure.
func (l Location) At(place Location) Location {
	if l.HasAddress() || l.Empty() && place.HasAddress() {
		if l.Empty() {
			return place
		}
		return l
	}
	if !place.HasAddress() {
		return Location{}
	}
	place.Floor, place.Room = l.Floor, l.Room
	return place
}

// CivicAddress is the location as Asterisk's geolocation takes a civic address
// (GEOLOC_PROFILE(location_info)): the elements of RFC 4119 and 5139, quoted. ""
// without an address, which sends none.
func (l Location) CivicAddress() string {
	if !l.HasAddress() {
		return ""
	}
	var b strings.Builder
	for _, e := range []struct{ name, value string }{
		{"country", l.Country}, {"A1", l.State}, {"A3", l.City}, {"RD", l.Street}, {"HNO", l.HouseNumber},
		{"PC", l.PostalCode}, {"FLR", l.Floor}, {"ROOM", l.Room},
	} {
		if e.value == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		b.WriteString(e.name + `="` + civicValue.Replace(e.value) + `"`)
	}
	return b.String()
}

// civicValue takes out what would end a quoted value or start an expression in
// Asterisk's dial plan; an address needs none of it.
var civicValue = strings.NewReplacer(`"`, "'", `\`, "/", "$", "", "{", "(", "}", ")", "[", "(", "]", ")", ";", ",")

// String is the location in one line, as a notice shows it: "350 Fifth Avenue,
// New York, NY 10118, US".
func (l Location) String() string {
	join := func(sep string, parts ...string) string {
		out := parts[:0]
		for _, p := range parts {
			if p != "" {
				out = append(out, p)
			}
		}
		return strings.Join(out, sep)
	}
	return join(", ", join(" ", l.HouseNumber, l.Street), l.City, join(" ", l.State, l.PostalCode), l.Country)
}

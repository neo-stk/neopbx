package onsite

import (
	"errors"
	"testing"
)

func office() Location {
	return Location{HouseNumber: "350", Street: "Fifth Avenue", City: "New York", State: "NY", PostalCode: "10118", Country: "US", Floor: "3"}
}

func TestWhereAPhoneIs(t *testing.T) {
	home := Location{HouseNumber: "12", Street: "Elm Street", City: "Albany", State: "NY", PostalCode: "12207", Country: "US"}
	room := office()
	room.Floor, room.Room = "7", "712"
	for _, c := range []struct {
		name               string
		phone, place, want Location
	}{
		{"no place of its own", Location{}, office(), office()},
		{"a floor and a room at the site", Location{Floor: "7", Room: "712"}, office(), room},
		{"an address of its own", home, office(), home},
		{"a room at a site without an address", Location{Room: "712"}, Location{}, Location{}},
		{"nothing known", Location{}, Location{}, Location{}},
	} {
		if got := c.phone.At(c.place); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestALocationIsWhole(t *testing.T) {
	for _, c := range []struct {
		field   string
		refines bool
		change  func(*Location)
	}{
		{"", false, func(*Location) {}},
		{"", false, func(l *Location) { *l = Location{} }},
		{"", true, func(l *Location) { *l = Location{Room: "712"} }},
		{"street", false, func(l *Location) { *l = Location{Room: "712"} }},
		{"street", true, func(l *Location) { l.Street = " " }},
		{"city", false, func(l *Location) { l.City = "" }},
		{"state", false, func(l *Location) { l.State = "New York" }},
		{"postal_code", false, func(l *Location) { l.PostalCode = "1011" }},
		{"country", false, func(l *Location) { l.Country = "USA" }},
		{"room", false, func(l *Location) { l.Room = "7\n12" }},
	} {
		l := office()
		c.change(&l)
		err := l.Clean(c.refines)
		var p *Problem
		if errors.As(err, &p); (p == nil) != (c.field == "") || p != nil && p.Field != c.field {
			t.Errorf("want a problem with %q, got %v", c.field, err)
		}
	}
}

// What a person types can neither end a value nor reach the dial plan.
func TestACivicAddressKeepsToItsValues(t *testing.T) {
	l := office()
	l.Room = `7", A1="CA ${EXTEN}\`
	want := `country="US", A1="NY", A3="New York", RD="Fifth Avenue", HNO="350", PC="10118", FLR="3", ROOM="7', A1='CA (EXTEN)/"`
	if got := l.CivicAddress(); got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if got := (Location{Room: "712"}).CivicAddress(); got != "" {
		t.Errorf("a room without an address gives %q", got)
	}
}

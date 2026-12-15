package engine

import (
	"context"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A device at a site with its own country (P156): a German server, a site
// in Austria whose department d1 has its own emergency line (trunk 2, an
// Austrian line). Austria's emergency numbers in all their forms are
// emergency calls from that device and leave through the department's
// line first, then the server's and every other line; the server's own
// numbers stay emergency calls too. Without a caller ID of the device,
// the extension or the department, each line shows its own number, never
// the server's emergency caller ID (the head office's address). A
// device of the head office does not read Austria's numbers.
func TestADeviceAtASiteWithItsOwnCountryReadsItsEmergencyNumbers(t *testing.T) {
	de, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	r := &Routing{
		Plan: de,
		Trunks: map[string]Trunk{
			"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
			"2": {ID: "2", Name: "Carrier AT", Enabled: true, Outbound: true, MainNumber: "+43123456000",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
		},
		Outbound:            []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}, {ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"2"}}},
		Emergency:           EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		DepartmentEmergency: map[string]EmergencyRoute{"d1": {TrunkID: "2"}},
	}
	vienna := Device{ID: "v1", ExtensionID: "x", Country: "AT", EmergencyDepartment: "d1"}
	office := Device{ID: "o1", ExtensionID: "x"}
	u := Extension{ID: "x", Number: "201", DepartmentID: "d1", OutboundCalls: OutboundInternal}
	decide := func(dev Device, dialled string) Decision {
		t.Helper()
		d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, dev, dialled, false)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct{ dialled, want string }{
		{"133", "133"}, {"144", "144"}, {"122", "122"}, {"+43133", "133"}, {"0043133", "133"}, {"9133", "133"},
		{"#31#133", "133"}, {"133#", "133"}, {"133,5", "133"}, {"112", "112"}, {"110", "110"}, {"+49110", "110"},
	} {
		d := decide(vienna, c.dialled)
		if d.Kind != DecideEmergency || d.Number != c.want {
			t.Fatalf("%s from the site: %+v, want an emergency call to %s", c.dialled, d, c.want)
		}
		var ids, cids []string
		for _, x := range d.Trunks {
			ids, cids = append(ids, x.TrunkID), append(cids, x.CallerIDE164)
		}
		if !slices.Equal(ids, []string{"2", "1"}) || !slices.Equal(cids, []string{"+43123456000", "+493023125000"}) {
			t.Fatalf("%s from the site goes out over %v showing %v, want the department's line first, each with its own number", c.dialled, ids, cids)
		}
	}
	// The department's own caller ID wins over the lines' numbers.
	r.DepartmentEmergency["d1"] = EmergencyRoute{TrunkID: "2", CallerID: "+43123456789"}
	if d := decide(vienna, "133"); d.Trunks[0].CallerIDE164 != "+43123456789" || d.Trunks[1].CallerIDE164 != "+43123456789" {
		t.Fatalf("with the department's caller ID: %+v", d.Trunks)
	}
	// The head office's devices do not read Austria's numbers; 112 and
	// 110 they do.
	for _, n := range []string{"133", "+43133", "0043133"} {
		if d := decide(office, n); d.Kind == DecideEmergency {
			t.Fatalf("%s from the head office: %+v", n, d)
		}
	}
	for _, n := range []string{"112", "110"} {
		if d := decide(office, n); d.Kind != DecideEmergency {
			t.Fatalf("%s from the head office: %+v", n, d)
		}
	}
	// Where the phone is decides (P156a): the extension of the Vienna
	// phone moved to the head office's department d0, or someone of d0
	// logged in at it as a hot desk. Its calls still take d1's line
	// first and d1's number, never the visitor's own number.
	r.DepartmentEmergency["d0"] = EmergencyRoute{CallerID: "+493023125100"}
	for _, visitor := range []Extension{
		{ID: "y", Number: "202", DepartmentID: "d0", OutboundCalls: OutboundInternal},
		{ID: "z", Number: "203", DepartmentID: "d0", OutboundCalls: OutboundInternal, EmergencyCallerID: "+493023125203"},
	} {
		for _, n := range []string{"133", "144", "112"} {
			d, err := Decide(context.Background(), NewMemoryDirectory(), r, visitor, vienna, n, false)
			if err != nil || d.Kind != DecideEmergency || d.Trunks[0].TrunkID != "2" || d.Trunks[0].CallerIDE164 != "+43123456789" ||
				d.Trunks[1].CallerIDE164 != "+43123456789" {
				t.Fatalf("%s from the Vienna phone with %s on it: %+v %v", n, visitor.ID, d.Trunks, err)
			}
		}
	}
	// An extension of d1 with its own number keeps it on the Vienna phone.
	own := Extension{ID: "w", Number: "204", DepartmentID: "d1", OutboundCalls: OutboundInternal, EmergencyCallerID: "+43123456204"}
	if d, _ := Decide(context.Background(), NewMemoryDirectory(), r, own, vienna, "133", false); d.Trunks[0].CallerIDE164 != "+43123456204" {
		t.Fatalf("the department's own extension number: %+v", d.Trunks)
	}
	// A phone app of a d1 person, at no site, takes d1's country and line
	// (P156a); the Routing knows d1's country for the page.
	r.DepartmentCountry = map[string]string{"d1": "AT"}
	app := r.DepartmentDevice("d1")
	app.ID, app.ExtensionID = "app1", "x"
	if d := decide(app, "133"); d.Kind != DecideEmergency || d.Trunks[0].TrunkID != "2" || d.Trunks[0].CallerIDE164 != "+43123456789" {
		t.Fatalf("133 from the phone app of a d1 person: %+v", d)
	}
	if d := decide(app, "112"); d.Trunks[0].TrunkID != "2" || d.Trunks[0].CallerIDE164 == "+493023125000" {
		t.Fatalf("112 from the phone app shows the server's number: %+v", d.Trunks)
	}
	// A site in the server's own country reads as the head office.
	if d := decide(Device{ID: "b1", ExtensionID: "x", Country: "DE"}, "133"); d.Kind == DecideEmergency {
		t.Fatalf("133 from a site in Germany: %+v", d)
	}
}

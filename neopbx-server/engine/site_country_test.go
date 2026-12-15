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
	vienna := Device{ID: "v1", ExtensionID: "x", Country: "AT"}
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
		{"#31#133", "133"}, {"112", "112"}, {"110", "110"}, {"+49110", "110"},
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
	// A site in the server's own country reads as the head office.
	if d := decide(Device{ID: "b1", ExtensionID: "x", Country: "DE"}, "133"); d.Kind == DecideEmergency {
		t.Fatalf("133 from a site in Germany: %+v", d)
	}
}

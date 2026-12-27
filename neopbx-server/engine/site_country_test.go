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
			"2": {ID: "2", Name: "Carrier AT", Enabled: true, Outbound: true, MainNumber: "+43103456000",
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
		if !slices.Equal(ids, []string{"2", "1"}) || !slices.Equal(cids, []string{"+43103456000", "+493023125000"}) {
			t.Fatalf("%s from the site goes out over %v showing %v, want the department's line first, each with its own number", c.dialled, ids, cids)
		}
	}
	// The department's own caller ID wins over the lines' numbers.
	r.DepartmentEmergency["d1"] = EmergencyRoute{TrunkID: "2", CallerID: "+43103456789"}
	if d := decide(vienna, "133"); d.Trunks[0].CallerIDE164 != "+43103456789" || d.Trunks[1].CallerIDE164 != "+43103456789" {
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
			if err != nil || d.Kind != DecideEmergency || d.Trunks[0].TrunkID != "2" || d.Trunks[0].CallerIDE164 != "+43103456789" ||
				d.Trunks[1].CallerIDE164 != "+43103456789" {
				t.Fatalf("%s from the Vienna phone with %s on it: %+v %v", n, visitor.ID, d.Trunks, err)
			}
		}
	}
	// An extension of d1 with its own number keeps it on the Vienna phone.
	own := Extension{ID: "w", Number: "204", DepartmentID: "d1", OutboundCalls: OutboundInternal, EmergencyCallerID: "+43103456204"}
	if d, _ := Decide(context.Background(), NewMemoryDirectory(), r, own, vienna, "133", false); d.Trunks[0].CallerIDE164 != "+43103456204" {
		t.Fatalf("the department's own extension number: %+v", d.Trunks)
	}
	// A phone app of a d1 person, at no site, takes d1's country and line
	// (P156a); the Routing knows d1's country for the page.
	r.DepartmentCountry = map[string]string{"d1": "AT"}
	app := r.DepartmentDevice("d1")
	app.ID, app.ExtensionID = "app1", "x"
	if d := decide(app, "133"); d.Kind != DecideEmergency || d.Trunks[0].TrunkID != "2" || d.Trunks[0].CallerIDE164 != "+43103456789" {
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

// Where the phone is decides for every site (P156b): a German server, a
// Vienna department V (Austria, Carrier AT, caller ID +43103456100), a
// head office department HQ with no line of its own and the Berlin site
// of no department, and a Hamburg site of department H with its own
// caller ID. A desk phone or hot desk at Berlin with a V extension or a V
// visitor dials as Berlin does: 112 and 110 over the server's line first
// with the server's caller ID, 133 no emergency number. An HQ extension
// at Berlin keeps its own caller ID. At Hamburg any extension takes H's
// line and caller ID, H's own extension its own. Only a phone at no site
// follows its extension's department.
func TestWhereThePhoneIsDecidesForEverySite(t *testing.T) {
	de, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	r := &Routing{
		Plan: de,
		Trunks: map[string]Trunk{
			"1": {ID: "1", Name: "Carrier DE", Enabled: true, Outbound: true, MainNumber: "+493023125000",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
			"2": {ID: "2", Name: "Carrier AT", Enabled: true, Outbound: true, MainNumber: "+43103456000",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
			"3": {ID: "3", Name: "Carrier HH", Enabled: true, Outbound: true, MainNumber: "+494066969010",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
		},
		Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		DepartmentEmergency: map[string]EmergencyRoute{
			"V": {TrunkID: "2", CallerID: "+43103456100"},
			"H": {TrunkID: "3", CallerID: "+494066969110"},
		},
		DepartmentCountry: map[string]string{"V": "AT"},
	}
	vExt := Extension{ID: "v", Number: "301", DepartmentID: "V", EmergencyCallerID: "+43103456201", OutboundCalls: OutboundInternal}
	hqExt := Extension{ID: "q", Number: "201", DepartmentID: "HQ", EmergencyCallerID: "+493023125201", OutboundCalls: OutboundInternal}
	hExt := Extension{ID: "h", Number: "401", DepartmentID: "H", EmergencyCallerID: "+494066969210", OutboundCalls: OutboundInternal}
	berlin := Device{ID: "b1", AtSite: true}
	hamburg := Device{ID: "h1", AtSite: true, EmergencyDepartment: "H"}
	app := r.DepartmentDevice("V")
	for _, c := range []struct {
		name     string
		u        Extension
		dev      Device
		dialled  string
		emerg    bool
		trunks   []string
		callerID string
	}{
		{"Berlin desk, V extension, 112", vExt, berlin, "112", true, []string{"1", "2", "3"}, "+493023125000"},
		{"Berlin desk, V extension, 110", vExt, berlin, "110", true, []string{"1", "2", "3"}, "+493023125000"},
		{"Berlin desk, V extension, 133", vExt, berlin, "133", false, nil, ""},
		{"Berlin desk, HQ extension, 112", hqExt, berlin, "112", true, []string{"1", "2", "3"}, "+493023125201"},
		{"Hamburg desk, V extension, 112", vExt, hamburg, "112", true, []string{"3", "1", "2"}, "+494066969110"},
		{"Hamburg desk, HQ extension, 112", hqExt, hamburg, "112", true, []string{"3", "1", "2"}, "+494066969110"},
		{"Hamburg desk, H extension, 112", hExt, hamburg, "112", true, []string{"3", "1", "2"}, "+494066969210"},
		{"V app at no site, 133", vExt, app, "133", true, []string{"2", "1", "3"}, "+43103456201"},
		{"V desk at no site, 112", vExt, Device{ID: "n1"}, "112", true, []string{"2", "1", "3"}, "+43103456201"},
	} {
		d, err := Decide(context.Background(), NewMemoryDirectory(), r, c.u, c.dev, c.dialled, false)
		if err != nil {
			t.Fatal(err)
		}
		if (d.Kind == DecideEmergency) != c.emerg {
			t.Errorf("%s: %s, want emergency %v", c.name, d.Kind, c.emerg)
			continue
		}
		if !c.emerg {
			continue
		}
		var ids []string
		for _, x := range d.Trunks {
			ids = append(ids, x.TrunkID)
			if x.CallerIDE164 != c.callerID {
				t.Errorf("%s: caller ID %s on trunk %s, want %s", c.name, x.CallerIDE164, x.TrunkID, c.callerID)
			}
		}
		if !slices.Equal(ids, c.trunks) {
			t.Errorf("%s: trunks %v, want %v", c.name, ids, c.trunks)
		}
	}
}

// Each line gets an emergency call's caller ID as its own country writes it: the line
// of a site's country in that country's form, every other line in the server's (#2525).
func TestAnEmergencyCallerIDIsWrittenAsTheLinesCountryWritesIt(t *testing.T) {
	de, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	r := &Routing{
		Plan: de,
		Trunks: map[string]Trunk{
			"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, CallerIDFormat: numbering.FormatNational},
			"2": {ID: "2", Name: "Carrier AT", Enabled: true, Outbound: true, CallerIDFormat: numbering.FormatNational},
		},
		Emergency: EmergencyRoute{TrunkID: "1"},
	}
	u := Extension{ID: "x", Number: "201", DepartmentID: "d1", OutboundCalls: OutboundInternal}
	vienna := Device{ID: "v1", ExtensionID: "x", Country: "AT", EmergencyDepartment: "d1"}
	office := Device{ID: "o1", ExtensionID: "x"}
	for _, c := range []struct {
		name, callerID string
		dev            Device
		at, de         string
	}{
		{"an Austrian number from Vienna", "+43103456789", vienna, "0103456789", "0043103456789"},
		{"a German number from Vienna", "+493023125000", vienna, "00493023125000", "03023125000"},
		{"a German number from the head office", "+493023125000", office, "03023125000", "03023125000"},
	} {
		r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "2", CallerID: c.callerID}}
		d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, c.dev, "112", false)
		if err != nil || d.Kind != DecideEmergency || len(d.Trunks) != 2 || d.Trunks[0].TrunkID != "2" {
			t.Fatalf("%s: %+v %v", c.name, d, err)
		}
		if got := [2]string{d.Trunks[0].CallerID, d.Trunks[1].CallerID}; got != [2]string{c.at, c.de} {
			t.Errorf("%s: the lines get %v, want %v", c.name, got, [2]string{c.at, c.de})
		}
	}
	// The department's emergency line is the server's own, a German one: it
	// would take 0103456789 for a German number
	r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "1", CallerID: "+43103456789"}}
	d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, vienna, "112", false)
	if err != nil || d.Trunks[0].TrunkID != "1" || d.Trunks[0].CallerID != "0043103456789" {
		t.Errorf("over the server's line: %+v %v", d.Trunks, err)
	}
}

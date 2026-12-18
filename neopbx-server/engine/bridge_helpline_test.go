package engine

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A help line never goes across a bridge (#1827), whatever the bridge's
// prefix: dialled behind an outside-line 9, under a prefix saved before
// the check got stricter, or from a site in another country added after
// the bridge. Each goes out through the outbound rules instead.
func TestAHelpLineNeverGoesAcrossABridge(t *testing.T) {
	de, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	here := Device{ID: "o1", ExtensionID: "x"}
	inFrance := Device{ID: "p1", ExtensionID: "x", Country: "FR", EmergencyDepartment: "d1"}
	for _, c := range []struct {
		name, prefix, dialled string
		dev                   Device
		helpLine              bool
	}{
		{"behind an outside-line 9", "91", "9116117", here, true},
		{"under a prefix saved before the check", "116", "116117", here, true},
		{"from a site in France added after the bridge", "39", "3919", inFrance, false},
	} {
		r := &Routing{
			Plan:     de,
			AreaCode: "30",
			Trunks: map[string]Trunk{
				"1":  {ID: "1", Name: "Carrier", Enabled: true, Outbound: true, MainNumber: "+493023125000", DialFormat: numbering.FormatNational},
				"b7": {ID: "b7", Name: "Other", Enabled: true, Inbound: true, Outbound: true, Bridge: &BridgeLink{Prefix: c.prefix, LocalID: "srvhere"}},
			},
			Outbound:          []OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "r1", TrunkIDs: []string{"1"}}},
			DepartmentCountry: map[string]string{"d1": "FR"},
		}
		u := Extension{ID: "x", Number: "201", DepartmentID: "d1", OutboundCalls: OutboundAll}
		d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, c.dev, c.dialled, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Trunks) == 0 || d.Trunks[0].TrunkID != "1" {
			t.Errorf("%s: %s went out as %+v, want the carrier", c.name, c.dialled, d)
		}
		if c.helpLine && (!d.HelpLine || d.Number != "+49116117") {
			t.Errorf("%s: %s went out as %s, help line %v; want +49116117 as a help line", c.name, c.dialled, d.Number, d.HelpLine)
		}
	}
	// A bridge still takes what is no help line
	r := &Routing{Plan: de, AreaCode: "30", Trunks: map[string]Trunk{
		"b7": {ID: "b7", Name: "Other", Enabled: true, Inbound: true, Outbound: true, Bridge: &BridgeLink{Prefix: "39", LocalID: "srvhere"}},
	}}
	u := Extension{ID: "x", Number: "201", OutboundCalls: OutboundAll}
	d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, here, "39201", false)
	if err != nil || len(d.Trunks) == 0 || d.Trunks[0].TrunkID != "b7" {
		t.Errorf("39201 across the bridge: %+v %v", d, err)
	}
}

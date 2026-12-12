package provisioning

import (
	"strings"
	"testing"
)

// TestTheSnomPA1PlusButtonDialsKeyOne: the PA1+ has no function keys; its
// small button dials what key 1 dials (pa1_nr_to_dial), a button left out
// or emptied keeps the number set on the unit, and any other key kind is
// refused. Its placeholder names on the MAC path answer too.
func TestTheSnomPA1PlusButtonDialsKeyOne(t *testing.T) {
	c, drivers := testDrivers(t)
	d := drivers["snom"]
	m := c.Model("snom-pa1p")
	mac := macFor("snom")
	render := func(p Profile) string {
		t.Helper()
		r, err := d.Render(d.Files(m, mac)[0], RenderInput{Profile: &p, Model: m, MAC: mac})
		if err != nil {
			t.Fatal(err)
		}
		return string(r.Body)
	}
	p := sampleProfile(m.ID, mac, 1)
	p.Keys = []Key{{Index: 1, Kind: KeySpeedDial, Value: "600"}}
	body := render(p)
	if !strings.Contains(body, `<pa1_nr_to_dial perm="RW">600</pa1_nr_to_dial>`) || strings.Contains(body, "<fkey") {
		t.Errorf("key 1 on a PA1+:\n%s", body)
	}
	for _, keys := range [][]Key{nil, {{Index: 1, Kind: KeyNone}}} {
		p.Keys = keys
		if body := render(p); strings.Contains(body, "pa1_nr_to_dial") {
			t.Errorf("keys %v write the button number:\n%s", keys, body)
		}
	}
	for _, k := range []Key{{Index: 1, Kind: KeyBLF, Value: "202"}, {Index: 1, Kind: KeySpeedDial, Value: "+493023125123"}} {
		p.Keys = []Key{k}
		if !refusedByDriver(d, m, mac, p) {
			t.Errorf("key %+v is not refused", k)
		}
	}
	for _, name := range []string{"snomPA1P.htm", "snomPA1P-000413AABB01.htm"} {
		if _, _, ok := d.(*snomDriver).BootstrapFile(name); !ok {
			t.Errorf("the MAC path does not answer %s", name)
		}
	}
}

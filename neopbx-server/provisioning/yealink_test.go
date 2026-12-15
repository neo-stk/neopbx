package provisioning

import (
	"strings"
	"testing"
)

// The send key goes off only where Yealink documents features.key_as_send
// (P157): on the firmware 86 desk and conference phones, not on the
// CP925 and CP935W Yealink leaves out, not on the firmware 83 and 84
// phones nor the W70B DECT base, whose guides NeoPBX has not checked.
func TestYealinkTurnsTheSendKeyOffOnlyWhereYealinkDocumentsIt(t *testing.T) {
	cat, drivers := testDrivers(t)
	for model, want := range map[string]bool{
		"yealink-t54w": true, "yealink-t46s": true, "yealink-t44u": true, "yealink-cp920": true,
		"yealink-cp925": false, "yealink-cp935w": false, "yealink-t46g": false, "yealink-t40p": false, "yealink-w70b": false,
	} {
		m := cat.Model(model)
		if m == nil {
			t.Fatalf("no model %s", model)
		}
		mac := macFor(m.VendorID)
		p := sampleProfile(model, mac, 1)
		p.Keys = nil
		var files string
		for _, spec := range drivers[m.VendorID].Files(m, mac) {
			r, err := drivers[m.VendorID].Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
			if err != nil {
				t.Fatalf("%s %s: %v", model, spec.Name, err)
			}
			files += string(r.Body)
		}
		if got := strings.Contains(files, "features.key_as_send = 0"); got != want {
			t.Errorf("%s (firmware %s): send key off %v, want %v", model, m.Firmware, got, want)
		}
	}
}

package provisioning

import (
	"bytes"
	"strings"
	"testing"
)

// Every model renders a phone whose device requires SRTP (#436): its file
// then says so, or a warning names what the phone cannot do, so the admin
// is not left with a phone that the endpoint answers with 488.
func TestEveryModelRendersRequiredSRTP(t *testing.T) {
	c, drivers := testDrivers(t)
	for _, v := range c.Vendors() {
		for _, m := range v.Models {
			d, mac := drivers[m.VendorID], macFor(m.VendorID)
			render := func(mode string) ([]byte, []string) {
				t.Helper()
				p := sampleProfile(m.ID, mac, 1)
				p.Keys = nil
				p.Server.SRTP = mode
				var body []byte
				var warnings []string
				for _, spec := range d.Files(m, mac) {
					r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
					if err != nil {
						t.Fatalf("%s with SRTP %s: %v", m.ID, mode, err)
					}
					body = append(body, r.Body...)
					warnings = append(warnings, r.Warnings...)
				}
				return body, warnings
			}
			optional, _ := render(SRTPOptional)
			required, warnings := render(SRTPRequired)
			if bytes.Equal(optional, required) && !strings.Contains(strings.Join(warnings, "\n"), "SRTP") {
				t.Errorf("%s writes required SRTP as optional and says nothing", m.ID)
			}
		}
	}
}

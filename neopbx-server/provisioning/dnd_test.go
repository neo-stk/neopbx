package provisioning

import (
	"strings"
	"testing"
)

// The do not disturb button of the makers' own phones dials the codes of the
// person's status, and nothing while there are none (#2624). A model whose
// maker documents no such setting gets none.
func TestTheDoNotDisturbButtonDialsTheStatusCodes(t *testing.T) {
	c, drivers := testDrivers(t)
	for _, tc := range []struct {
		model     string
		with, off []string
	}{
		{"yealink-t54w", []string{"features.dnd.on_code = *32\n", "features.dnd.off_code = *30\n"},
			[]string{"features.dnd.on_code = %NULL%\n", "features.dnd.off_code = %NULL%\n"}},
		{"yealink-t58w", []string{"features.dnd.on_code = *32\n"}, []string{"features.dnd.on_code = %NULL%\n"}},
		{"yealink-w70b", []string{"account.1.dnd.on_code = *32\n", "account.1.dnd.off_code = *30\n"},
			[]string{"account.1.dnd.on_code = %NULL%\n"}},
		{"grandstream-grp2612", []string{`account.1.featureCodes.dndOn">*32<`, `account.1.featureCodes.dndOff">*30<`, `account.1.featureCodes.callFeatures">No<`},
			[]string{`account.1.featureCodes.dndOn"><`, `account.1.featureCodes.callFeatures">Yes<`}},
		{"grandstream-grp2601", []string{`account.1.featureCodes.dndOn">*32<`, `account.1.featureCodes.callFeatures">Disabled<`},
			[]string{`account.1.featureCodes.callFeatures">Enabled<`}},
		{"grandstream-gxv3470", []string{`account.1.featureCodes.dndOn">*32<`}, []string{`account.1.featureCodes.dndOn"><`}},
		{"snom-d385", []string{`<dnd_on_code perm="R">*32</dnd_on_code>`, `<dnd_off_code perm="R">*30</dnd_off_code>`},
			[]string{`<dnd_on_code perm="R"></dnd_on_code>`}},
		{"snom-c620", []string{"sip_account.1.access_code_dnd_on = *32\n", "sip_account.1.access_code_dnd_off = *30\n"},
			[]string{"sip_account.1.access_code_dnd_on = %NULL\n"}},
		{"ale-m5", []string{`id="TelephonyDndOnCode" value="*32"`, `id="TelephonyDndOffCode" value="*30"`},
			[]string{`id="TelephonyDndOnCode" value=""`}},
		{"grandstream-gxp1630", nil, nil},
		{"fanvil-x6", nil, nil},
	} {
		t.Run(tc.model, func(t *testing.T) {
			m := c.Model(tc.model)
			if m == nil {
				t.Fatal("no such model")
			}
			vendor, _, _ := strings.Cut(tc.model, "-")
			mac := macFor(vendor)
			files := func(on, off string) string {
				t.Helper()
				p := sampleProfile(m.ID, mac, 1)
				p.Codecs, p.Keys, p.DNDOn, p.DNDOff = []string{CodecPCMA}, nil, on, off
				var all strings.Builder
				for _, spec := range drivers[vendor].Files(m, mac) {
					r, err := drivers[vendor].Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
					if err != nil {
						t.Fatalf("%s: %v", spec.Name, err)
					}
					all.Write(r.Body)
				}
				return all.String()
			}
			with, off := files("*32", "*30"), files("", "")
			if tc.with == nil && (strings.Contains(with, "*32") || with != off) {
				t.Error("a setting the maker does not document is written")
			}
			for _, s := range tc.with {
				if !strings.Contains(with, s) {
					t.Errorf("the file lacks %q", s)
				}
			}
			for _, s := range tc.off {
				if !strings.Contains(off, s) {
					t.Errorf("without codes the file lacks %q", s)
				}
			}
		})
	}
}

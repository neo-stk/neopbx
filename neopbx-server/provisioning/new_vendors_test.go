package provisioning

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const (
	fanvilTestAgent      = "Fanvil X303/2.12.24.19 00:00:5E:00:53:01"
	grandstreamTestAgent = "Grandstream GRP2624 1.0.15.23 00:00:5E:00:53:02"
)

type grandstreamDocument struct {
	XMLName xml.Name `xml:"gs_provision"`
	MAC     string   `xml:"mac"`
	Config  struct {
		Version string `xml:"version,attr"`
		Items   []struct {
			XMLName xml.Name
			Name    string `xml:"name,attr"`
			Value   string `xml:",chardata"`
			Child   []struct {
				XMLName xml.Name
			} `xml:",any"`
		} `xml:",any"`
	} `xml:"config"`
}

var pValueName = regexp.MustCompile(`^P[0-9]+$`)

func grandstreamParameters(t *testing.T, data []byte) (grandstreamDocument, map[string][]string) {
	t.Helper()
	var doc grandstreamDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	out := make(map[string][]string)
	for _, item := range doc.Config.Items {
		name := item.Name
		switch doc.Config.Version {
		case "1":
			name = item.XMLName.Local
			if !pValueName.MatchString(name) || item.Name != "" {
				t.Fatalf("unexpected numbered parameter: %+v", item)
			}
		case "2":
			if item.XMLName.Local != "item" || name == "" {
				t.Fatalf("unexpected named parameter: %+v", item)
			}
		default:
			t.Fatalf("unexpected config version %q", doc.Config.Version)
		}
		if len(item.Child) != 0 || len(out[name]) != 0 {
			t.Fatalf("nested or repeated parameter %s", name)
		}
		out[name] = []string{item.Value}
	}
	return doc, out
}

func fanvilParameters(t *testing.T, data []byte) map[string][]string {
	t.Helper()
	rows := strings.Split(string(data), "\r\n")
	if len(rows) < 7 || rows[0] != "<<VOIP CONFIG FILE>>Version:2.0002" ||
		rows[2] != "<SIP CONFIG MODULE>" || rows[3] != "--SIP Line List--  :" ||
		rows[len(rows)-2] != "<<END OF FILE>>" || rows[len(rows)-1] != "" {
		t.Fatalf("invalid Fanvil file structure: %q", rows)
	}
	params := make(map[string][]string)
	for _, row := range rows[4 : len(rows)-2] {
		if row == "" {
			continue
		}
		key, value, ok := strings.Cut(row, " :")
		if !ok || !strings.HasPrefix(key, "SIP") || strings.ContainsAny(key+value, "\r\n") || len(params[key]) > 0 {
			t.Fatalf("invalid Fanvil parameter %q", row)
		}
		params[key] = []string{value}
	}
	return params
}

var _ = checksInjection("fanvil", injectionCheck{
	model: "fanvil-v64", read: fanvilParameters,
	unwritten: []string{"label", "admin_password", "key_label", "phonebook_name", "paging_label", "firmware_url"},
})

var _ = checksInjection("grandstream", injectionCheck{
	model: "grandstream-grp2624",
	read: func(t *testing.T, body []byte) map[string][]string {
		_, params := grandstreamParameters(t, body)
		return params
	},
	unwritten:   []string{"phonebook_name", "firmware_url"},
	keyLabelMax: 32,
})

func TestFanvilAndGrandstreamModelChanges(t *testing.T) {
	c, drivers := testDrivers(t)
	render := func(id, mac string, change func(*Profile)) (FileSpec, []byte) {
		t.Helper()
		m := c.Model(id)
		d := drivers[m.VendorID]
		p := sampleProfile(id, mac, 1)
		p.Keys = nil
		if change != nil {
			change(&p)
		}
		files := d.Files(m, mac)
		if len(files) != 1 {
			t.Fatalf("%s files: %v", id, files)
		}
		out, err := d.Render(files[0], RenderInput{Profile: &p, Model: m, MAC: mac})
		if err != nil {
			t.Fatal(err)
		}
		return files[0], out.Body
	}
	fanvilMAC := macFor("fanvil")
	xspec, xbody := render("fanvil-x303", fanvilMAC, nil)
	vspec, vbody := render("fanvil-v64", fanvilMAC, nil)
	if xspec.Name != fanvilMAC+".cfg" || xspec != vspec {
		t.Fatalf("Fanvil files: %v and %v", xspec, vspec)
	}
	x, v := fanvilParameters(t, xbody), fanvilParameters(t, vbody)
	if len(x["SIP5 Enable Reg"]) != 0 || one(t, v, "SIP12 Enable Reg") != "0" {
		t.Fatal("Fanvil account count did not follow the model")
	}
	if one(t, v, "SIP1 Phone Number") != "dev-17" || one(t, v, "SIP1 Register Port") != "5061" {
		t.Fatal("Fanvil account settings did not survive the model change")
	}

	grandstreamMAC := macFor("grandstream")
	gsSpec, grp := render("grandstream-grp2624", grandstreamMAC, func(p *Profile) {
		p.Keys = []Key{{Index: 34, Kind: KeyBLF, Line: 1, Value: "202", Label: "Reception"}}
	})
	htSpec, ht := render("grandstream-ht802v2", grandstreamMAC, nil)
	if gsSpec.Name != "cfg"+grandstreamMAC+".xml" || gsSpec != htSpec {
		t.Fatalf("Grandstream files: %v and %v", gsSpec, htSpec)
	}
	doc, params := grandstreamParameters(t, grp)
	if doc.MAC != grandstreamMAC || doc.Config.Version != "2" ||
		one(t, params, "pks.ext.2.keyMode") != "BLF" ||
		one(t, params, "account.12.enable") != "No" {
		t.Fatalf("GRP2624 did not write its accounts and module key")
	}
	doc, params = grandstreamParameters(t, ht)
	if doc.MAC != grandstreamMAC || doc.Config.Version != "1" ||
		one(t, params, "P271") != "1" || one(t, params, "P401") != "0" ||
		len(params["P501"]) != 0 {
		t.Fatal("HT802 V2 did not write exactly its two numbered ports")
	}

	m := c.Model("grandstream-grp2601")
	p := sampleProfile(m.ID, grandstreamMAC, 1)
	spec := drivers[m.VendorID].Files(m, grandstreamMAC)[0]
	if _, err := drivers[m.VendorID].Render(spec, RenderInput{Profile: &p, Model: m, MAC: grandstreamMAC}); !errors.Is(err, ErrInvalid) {
		t.Errorf("keys on %s: %v, want invalid profile", m.Name, err)
	}
}

func TestFanvilAndGrandstreamPhoneFilesRequireHTTPS(t *testing.T) {
	for _, tc := range []struct {
		vendor, model, ua, probe string
	}{
		{"fanvil", "fanvil-x303", fanvilTestAgent, "f0X303hw1.0.cfg"},
		{"grandstream", "grandstream-grp2624", grandstreamTestAgent, "cfg00005e005302"},
	} {
		t.Run(tc.vendor, func(t *testing.T) {
			e := newTestEnv(t)
			phone := e.phone(macFor(tc.vendor), tc.model, "17")
			m := e.svc.Catalog.Model(tc.model)
			d := e.svc.Drivers[tc.vendor]
			token := e.svc.Tokens.For(phone.ID, phone.TokenGeneration)
			probe := e.own(phone, tc.probe, tc.ua)
			if got := e.get(probe); got.status != http.StatusNotFound || e.lastFetch().Reason != ReasonUnknownFile {
				t.Fatalf("fall-through probe: HTTP %d (%s)", got.status, e.lastFetch().Reason)
			}
			for _, spec := range d.Files(m, phone.MAC) {
				req := e.own(phone, spec.Name, tc.ua)
				req.Secure = false
				got := e.get(req)
				if got.status != http.StatusNotFound || e.lastFetch().Reason != ReasonNeedsHTTPS ||
					strings.Contains(got.body, "sip-pass-17") {
					t.Fatalf("plain HTTP: HTTP %d (%s)", got.status, e.lastFetch().Reason)
				}
				req.Secure = true
				got = e.get(req)
				if got.status != http.StatusOK || !strings.Contains(got.body, "sip-pass-17") {
					t.Fatalf("HTTPS: HTTP %d (%s)", got.status, e.lastFetch().Reason)
				}
				bootstrap := PhoneRequest{File: spec.Name, UserAgent: tc.ua, Secure: false}
				if got := e.get(bootstrap); got.status != http.StatusNotFound ||
					strings.Contains(got.body, token) || strings.Contains(got.body, "sip-pass-17") {
					t.Fatalf("plain HTTP bootstrap: HTTP %d (%s)", got.status, e.lastFetch().Reason)
				}
				bootstrap.Secure = true
				got = e.get(bootstrap)
				if tc.vendor == "grandstream" && (got.status != http.StatusOK ||
					!strings.Contains(got.body, token) || strings.Contains(got.body, "sip-pass-17")) {
					t.Fatalf("HTTPS bootstrap: HTTP %d (%s)", got.status, e.lastFetch().Reason)
				}
				if tc.vendor == "fanvil" && got.status != http.StatusNotFound {
					t.Fatalf("Fanvil MAC path: HTTP %d", got.status)
				}
			}
		})
	}
}

// The preview of a file says the admin password is set, as the file does,
// and does not show it.
func TestThePreviewHasTheAdminPasswordLine(t *testing.T) {
	c, drivers := testDrivers(t)
	for id, line := range map[string]string{"mitel-6930": "admin password: ", "avaya-j179": "SET ADMIN_PASSWORD "} {
		m := c.Model(id)
		mac := macFor(m.VendorID)
		p := sampleProfile(id, mac, 1)
		p.AdminPassword = strings.Repeat("Abc12", 3)
		for _, spec := range drivers[m.VendorID].Files(m, mac) {
			if spec.Kind != FileConfig {
				continue
			}
			r, err := drivers[m.VendorID].Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac, Redacted: true})
			if err != nil {
				t.Fatal(err)
			}
			if body := strings.ReplaceAll(string(r.Body), `"`, ""); !strings.Contains(body, line+redactedPassword) || strings.Contains(body, p.AdminPassword) ||
				strings.Contains(fmt.Sprint(r.Warnings), "admin password") {
				t.Errorf("%s: %v\n%s", id, r.Warnings, body)
			}
		}
	}
}

func TestGrandstreamNamedAndNumberedSettings(t *testing.T) {
	c, drivers := testDrivers(t)
	for _, id := range []string{"grandstream-grp2624", "grandstream-dp752", "grandstream-ht802v2", "grandstream-gds3725"} {
		t.Run(id, func(t *testing.T) {
			m := c.Model(id)
			d := drivers[m.VendorID]
			mac := macFor(m.VendorID)
			p := sampleProfile(id, mac, 2)
			p.Keys = nil
			spec := d.Files(m, mac)[0]
			r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac, Redacted: true})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(r.Body), p.Lines[0].Password) || strings.Contains(string(r.Body), p.AdminPassword) {
				t.Fatal("preview exposed a password")
			}
			_, params := grandstreamParameters(t, r.Body)
			names := map[string]string{
				"GRP26xx": "account.2.sip.subscriber.password", "DP75x": "P4121", "HT80x V2": "P734", "GDS372x": "P406",
			}
			if got := one(t, params, names[m.Family]); got != redactedPassword {
				t.Fatalf("second account password: %s", got)
			}
		})
	}
}

func TestNewVendorUserAgents(t *testing.T) {
	_, drivers := testDrivers(t)
	for _, tc := range []struct {
		vendor, header, model, version, mac string
	}{
		{"fanvil", fanvilTestAgent, "X303", "2.12.24.19", macFor("fanvil")},
		{"fanvil", "X4U-V2 2.12.26.4", "X4U", "2.12.26.4", ""},
		{"grandstream", grandstreamTestAgent, "GRP2624", "1.0.15.23", macFor("grandstream")},
		{"grandstream", "Grandstream HT802V2/1.0.15.3", "HT802V2", "1.0.15.3", ""},
	} {
		t.Run(fmt.Sprintf("%s/%s", tc.vendor, tc.model), func(t *testing.T) {
			want := UserAgent{Model: tc.model, Firmware: tc.version, MAC: tc.mac}
			got, ok := drivers[tc.vendor].ParseUserAgent(tc.header)
			if !ok || got != want {
				t.Fatalf("got %+v (%t), want %+v", got, ok, want)
			}
		})
	}
}

package provisioning

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the golden files from this run")

// Every model of every vendor has golden files, so a new vendor touches
// no shared list. A vendor listed in someModelsGolden keeps the goldens of
// the models named there until it has all.
var someModelsGolden = map[string][]string{}

func testDrivers(t *testing.T) (*Catalog, Drivers) {
	t.Helper()
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDrivers(c)
	if err != nil {
		t.Fatal(err)
	}
	return c, d
}

// sampleProfile uses every part of a profile. Example numbers come from
// the range the Bundesnetzagentur keeps for made-up numbers (decision P24).
func sampleProfile(model, mac string, lines int) Profile {
	p := Profile{
		MAC: mac, Model: model,
		Lines: []Line{{Label: "201", DisplayName: "Anna Fischer", User: "dev-17", Password: "sip-pass-17", Extension: "201", VoicemailNumber: "*97"}},
		Server: Server{Host: "pbx.example.com", Port: 5061, Transport: TransportTLS, SRTP: SRTPOptional,
			TLSMinVersion: "1.2", RegisterSeconds: 600},
		Codecs:             []string{CodecG722, CodecPCMA, CodecPCMU},
		TimeZone:           "Europe/Berlin",
		NTPServers:         []string{"ntp1.example.com", "ntp2.example.com"},
		NTPIntervalSeconds: 3600,
		Language:           "de",
		Country:            "DE",
		AdminPassword:      "phone-admin-pw",
		Keys: []Key{
			{Index: 3, Kind: KeyBLF, Value: "202", Label: "Ben"},
			{Index: 4, Kind: KeySpeedDial, Value: "+493023125123", Label: "Office"},
			{Index: 5, Kind: KeyDTMF, Value: "*5", Label: "Door"},
			{Index: 6, Kind: KeyIntercom, Value: "203"},
			{Index: 7, Kind: KeyVoicemail},
			{Index: 8, Kind: KeyPark, Value: "700"},
		},
		Phonebook:       &Phonebook{Name: "Company", URL: "https://pbx.example.com/phonebook/abc.xml", RefreshSeconds: 3600},
		Firmware:        &Firmware{URL: "https://pbx.example.com/firmware/image.rom", Version: "1.2.3"},
		Syslog:          &Syslog{Host: "log.example.com", Port: 514, Transport: TransportUDP, Level: 6},
		Network:         Network{VLANID: 20, VLANPriority: 5, LLDP: true},
		Paging:          []PagingGroup{{Address: "239.1.1.1:5000", Label: "All"}},
		ProvisioningURL: "https://pbx.example.com/provisioning/7/TOKEN/",
		ResyncMinutes:   1440,
		DNDOn:           "*32",
		DNDOff:          "*30",
	}
	if lines > 1 {
		p.Lines = append(p.Lines, Line{Label: "Door", DisplayName: "Door 1", User: "dev-18", Password: "sip-pass-18", Extension: "290", AutoAnswer: true})
		p.Keys = append(p.Keys, Key{Index: 2, Kind: KeyLine, Line: 2, Label: "Door"})
	}
	return p
}

func macFor(vendor string) string {
	switch vendor {
	case "snom":
		return "000413aabb01"
	case "fanvil":
		return "00005e005301"
	case "grandstream":
		return "00005e005302"
	case "auerswald":
		return "00005e005304"
	case "yealink":
		return "001565aabb01"
	default:
		// A new vendor gets an address of the documentation range
		// 00-00-5E-00-53-00 to -FF (RFC 7042) from its name, so it needs
		// no case here; 10 to FF leave the cases above alone
		h := fnv.New32a()
		h.Write([]byte(vendor))
		return fmt.Sprintf("00005e0053%02x", 0x10+h.Sum32()%0xf0)
	}
}

func TestGoldenFiles(t *testing.T) {
	c, drivers := testDrivers(t)
	var ids []string
	for _, v := range c.Vendors() {
		if some, ok := someModelsGolden[v.ID]; ok {
			ids = append(ids, some...)
			continue
		}
		for _, m := range v.Models {
			ids = append(ids, m.ID)
		}
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			m := c.Model(id)
			if m == nil {
				t.Fatalf("missing model %s", id)
			}
			d := drivers[m.VendorID]
			mac := macFor(m.VendorID)
			p := sampleProfile(id, mac, 2)
			if m.KeyCapacity() > 8 {
				// A key on the first expansion module, where the model has one
				if m.Expansion != nil {
					// Keys past the phone's own move to the module
					var own []Key
					for _, k := range p.Keys {
						if k.Index <= m.LineKeys {
							own = append(own, k)
						}
					}
					p.Keys = append(own, Key{Index: m.LineKeys + 2, Kind: KeyBLF, Value: "204", Label: "Module"})
				}
			} else {
				p.Keys = []Key{{Index: 2, Kind: KeyLine, Line: 2}}
			}
			if m.Lines < len(p.Lines) {
				p.Lines = p.Lines[:m.Lines]
				p.Keys = nil
			}
			if m.DECTHandsets > 0 {
				// Line n rings on handset n, as Service.Profile writes it
				for i := range p.Lines {
					p.Lines[i].Handset = i + 1
					if m.HandsetIPUI {
						p.Lines[i].IPUI = fmt.Sprintf("02A1B2C3D%d", i+1)
					}
				}
			}
			if m.KeyCapacity() == 0 {
				p.Keys = nil
			} else if m.KeyCapacity() == 1 {
				p.Keys = []Key{{Index: 1, Kind: KeySpeedDial, Value: "202", Label: "Reception"}}
			}
			if m.VendorID == "grandstream" {
				p.AdminPassword = "ExampleAdminPassword17"
				if name := m.Vars["firmware_file"]; name != "" {
					p.Firmware.URL = "https://pbx.example.com/firmware/" + name
				}
			}
			if m.VendorID == "snom" {
				p.ProvisioningURL = "https://pbx.example.com/provisioning/7/TOKEN/snom-{mac}.xml"
			}
			for _, spec := range d.Files(m, mac) {
				r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
				if err != nil {
					t.Fatalf("%s: %v", spec.Name, err)
				}
				// Git stores text fixtures with LF. The vendors' readers
				// (readsFirmwareSettings) check an on-wire CRLF structure
				body := bytes.ReplaceAll(r.Body, []byte("\r\n"), []byte("\n"))
				compareGolden(t, filepath.Join("testdata", "golden", id, spec.Name), body)
				compareGolden(t, filepath.Join("testdata", "golden", id, spec.Name+".warnings"), []byte(strings.Join(r.Warnings, "\n")+"\n"))
			}
		})
	}
}

func TestGoldenBootstrapAndPlaceholders(t *testing.T) {
	c, drivers := testDrivers(t)
	for _, tc := range []struct{ vendor, name, model string }{
		{"yealink", "001565aabb01.cfg", "yealink-t54w"},
		{"yealink", "y000000000096.cfg", "yealink-t54w"},
		{"snom", "snomD385-000413AABB01.htm", "snom-d385"},
		{"snom", "snomD385.htm", "snom-d385"},
		{"grandstream", "cfg00005e005302.xml", "grandstream-grp2602"},
		{"grandstream", "cfg00005e005303.xml", "grandstream-ht802v2"},
	} {
		d := drivers[tc.vendor]
		spec, mac, ok := d.BootstrapFile(tc.name)
		if !ok {
			t.Fatalf("%s: not a bootstrap name", tc.name)
		}
		m := c.Model(tc.model)
		in := RenderInput{Model: m, MAC: mac}
		if spec.Kind == FileBootstrap {
			in.PhoneURL = d.PhoneURL("https://pbx.example.com/provisioning/7/TOKEN/")
		}
		r, err := d.Render(spec, in)
		if err != nil {
			t.Fatal(err)
		}
		compareGolden(t, filepath.Join("testdata", "golden", "bootstrap", tc.name), r.Body)
	}
}

func compareGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./provisioning/ -run Golden -update after a deliberate change)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from its golden file:\n%s", path, lineDiff(string(want), string(got)))
	}
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var b strings.Builder
	for i := 0; i < max(len(w), len(g)); i++ {
		var a, c string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			c = g[i]
		}
		if a != c {
			b.WriteString("line " + strconv.Itoa(i+1) + ":\n  want " + a + "\n  got  " + c + "\n")
		}
	}
	return b.String()
}

// yealinkLines reads a Yealink file the way the phone does: one
// "parameter = value" per line, comments after #.
func yealinkLines(t *testing.T, body []byte) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for i, line := range strings.Split(string(body), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, " = ")
		if !ok || !regexp.MustCompile(`^[a-z0-9_.]+$`).MatchString(k) {
			t.Fatalf("line %d is not parameter = value: %q", i+1, line)
		}
		out[k] = append(out[k], v)
	}
	return out
}

func one(t *testing.T, m map[string][]string, key string) string {
	t.Helper()
	v := m[key]
	if len(v) != 1 {
		t.Fatalf("%s appears %d times", key, len(v))
	}
	return v[0]
}

// TestAChangeOfModelChangesTheFiles moves one phone from a T54W to a T31G
// and from a D385 to a D140, and checks what changes with the model: the
// file names, the number of accounts and keys, and a key that no longer
// fits.
func TestAChangeOfModelChangesTheFiles(t *testing.T) {
	c, drivers := testDrivers(t)
	y := drivers["yealink"]
	mac := "001565aabb01"
	render := func(model string, p Profile) map[string]map[string][]string {
		m := c.Model(model)
		p.Model = model
		out := map[string]map[string][]string{}
		for _, spec := range y.Files(m, mac) {
			r, err := y.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
			if err != nil {
				t.Fatalf("%s %s: %v", model, spec.Name, err)
			}
			out[spec.Name] = yealinkLines(t, r.Body)
		}
		return out
	}
	p := sampleProfile("", mac, 1)
	p.Keys = []Key{{Index: 2, Kind: KeyBLF, Value: "202"}}
	big := render("yealink-t54w", p)
	small := render("yealink-t31g", p)
	if _, ok := big["y000000000096.cfg"]; !ok {
		t.Fatalf("the T54W's common file is missing: %v", keysOf(big))
	}
	if _, ok := small["y000000000123.cfg"]; !ok {
		t.Fatalf("the T31G's common file is missing: %v", keysOf(small))
	}
	if n := countPrefix(big["y000000000096.cfg"], "linekey.", ".type"); n != 27 {
		t.Errorf("T54W writes %d line keys, want 27", n)
	}
	if n := countPrefix(small["y000000000123.cfg"], "linekey.", ".type"); n != 2 {
		t.Errorf("T31G writes %d line keys, want 2", n)
	}
	if got := one(t, small["y000000000123.cfg"], "linekey.2.type"); got != "16" {
		t.Errorf("T31G key 2 has type %s, want 16 (BLF)", got)
	}
	if n := countPrefix(big[mac+".cfg"], "account.", ".enable"); n != 16 {
		t.Errorf("T54W writes %d accounts, want 16 (1 on, 15 off)", n)
	}
	if n := countPrefix(small[mac+".cfg"], "account.", ".enable"); n != 2 {
		t.Errorf("T31G writes %d accounts, want 2", n)
	}
	// A key on the T54W's expansion module does not fit a T31G
	p.Keys = []Key{{Index: 30, Kind: KeyBLF, Value: "202"}}
	_ = render("yealink-t54w", p)
	m := c.Model("yealink-t31g")
	p.Model = m.ID
	spec := y.Files(m, mac)[0]
	if _, err := y.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac}); !errors.Is(err, ErrInvalid) {
		t.Errorf("key 30 on a T31G: %v, want an invalid profile", err)
	}

	s := drivers["snom"]
	smac := "000413aabb01"
	snomRender := func(model string, p Profile) snomSettings {
		m := c.Model(model)
		p.Model, p.MAC = model, smac
		files := s.Files(m, smac)
		if len(files) != 1 || files[0].Name != "snom-000413AABB01.xml" {
			t.Fatalf("%s files: %+v", model, files)
		}
		r, err := s.Render(files[0], RenderInput{Profile: &p, Model: m, MAC: smac})
		if err != nil {
			t.Fatal(err)
		}
		return parseSnom(t, r.Body)
	}
	sp := sampleProfile("", smac, 1)
	sp.Keys = []Key{{Index: 2, Kind: KeyBLF, Value: "202"}}
	d385 := snomRender("snom-d385", sp)
	d140 := snomRender("snom-d140", sp)
	// Its own keys and those of the three modules it takes, attached or not (#2769)
	if len(d385.Keys) != 48+3*18 || len(d140.Keys) != 2 {
		t.Errorf("function keys: D385 %d (want 102), D140 %d (want 2)", len(d385.Keys), len(d140.Keys))
	}
	if d140.Keys[1].Value != "blf sip:202@pbx.example.com;user=phone" || d140.Keys[1].Idx != "1" {
		t.Errorf("D140 key 2: %+v", d140.Keys[1])
	}
	if got := len(d385.settings("user_active")); got != 12 {
		t.Errorf("D385 writes %d identities, want 12", got)
	}
	if got := len(d140.settings("user_active")); got != 2 {
		t.Errorf("D140 writes %d identities, want 2", got)
	}
	// A key on the D385's first expansion module has Snom's index 174 + 1
	sp.Keys = []Key{{Index: 50, Kind: KeySpeedDial, Value: "203"}}
	d385 = snomRender("snom-d385", sp)
	if len(d385.Keys) != 48+3*18 {
		t.Errorf("D385 with one module key writes %d keys, want 102", len(d385.Keys))
	}
	for _, k := range d385.Keys {
		if (k.Idx == "175") != (k.Value == "speed 203") {
			t.Errorf("module key: %+v", k)
		}
	}
}

func keysOf[V any](m map[string]V) []string { return sortedKeys(m) }

func countPrefix(m map[string][]string, prefix, suffix string) int {
	n := 0
	for k := range m {
		if strings.HasPrefix(k, prefix) && strings.HasSuffix(k, suffix) && strings.Count(k, ".") == strings.Count(prefix+"x"+suffix, ".") {
			n++
		}
	}
	return n
}

type snomSettings struct {
	XMLName  xml.Name `xml:"settings"`
	Settings struct {
		Items []struct {
			XMLName xml.Name
			Idx     string `xml:"idx,attr"`
			Perm    string `xml:"perm,attr"`
			Value   string `xml:",chardata"`
		} `xml:",any"`
	} `xml:"phone-settings"`
	Keys []struct {
		Idx     string `xml:"idx,attr"`
		Context string `xml:"context,attr"`
		Label   string `xml:"label,attr"`
		Value   string `xml:",chardata"`
	} `xml:"functionKeys>fkey"`
	Certificates []string `xml:"certificates>certificate"`
}

func (s snomSettings) settings(name string) []string {
	var out []string
	for _, it := range s.Settings.Items {
		if it.XMLName.Local == name {
			out = append(out, it.Value)
		}
	}
	return out
}

var _ = checksInjection("yealink", injectionCheck{model: "yealink-t54w", read: yealinkLines})

// Snom has no line label, and its driver sets no phone book and no paging
// yet
var _ = checksInjection("snom", injectionCheck{
	model: "snom-d385",
	read: func(t *testing.T, body []byte) map[string][]string {
		s := parseSnom(t, body)
		out := map[string][]string{}
		for _, it := range s.Settings.Items {
			name := it.XMLName.Local + "/" + it.Idx + "/" + it.Perm
			out[name] = append(out[name], it.Value)
		}
		for _, k := range s.Keys {
			name := "fkey/" + k.Idx + "/" + k.Context
			out[name] = append(out[name], k.Label, k.Value)
		}
		return out
	},
	unwritten: []string{"label", "phonebook_name", "paging_label"},
})

func parseSnom(t *testing.T, body []byte) snomSettings {
	t.Helper()
	var s snomSettings
	if err := xml.Unmarshal(body, &s); err != nil {
		t.Fatalf("the settings file is no XML: %v\n%s", err, body)
	}
	return s
}

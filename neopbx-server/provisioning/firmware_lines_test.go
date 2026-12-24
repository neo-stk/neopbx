package provisioning

import (
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// firmwareSettings reads the setting names out of a vendor's file, in the
// form its firmware line lists them. Each vendor registers its reader in
// its own test file (readsFirmwareSettings), so a new vendor touches no
// shared list.
var firmwareSettings = map[string]func(t *testing.T, body []byte) []string{}

func readsFirmwareSettings(vendor string, read func(t *testing.T, body []byte) []string) bool {
	firmwareSettings[vendor] = read
	return true
}

// xmlNode is any XML element with its attributes and children.
type xmlNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []xmlNode  `xml:",any"`
	Text     string     `xml:",chardata"`
}

// richProfile uses every part of a profile the model can take: as many
// lines as it holds, a key on every kind, one on the last expansion
// module, and every optional setting.
func richProfile(m *Model, mac string) Profile {
	p := sampleProfile(m.ID, mac, 2)
	p.KeyTransfer = KeyTransferAttended
	p.Lines = p.Lines[:min(len(p.Lines), m.Lines)]
	var keys []Key
	for _, k := range p.Keys {
		if k.Index <= m.KeyCapacity() && (k.Kind != KeyLine || k.Line <= len(p.Lines)) {
			keys = append(keys, k)
		}
	}
	if m.Expansion != nil {
		keys = append(keys, Key{Index: m.KeyCapacity(), Kind: KeyBLF, Value: "204", Label: "Module"})
	}
	p.Keys = keys
	return p
}

// TestFilesUseOnlyTheirFirmwaresSettings renders every model of a vendor
// with firmware lines and checks each setting of its files against the
// list of its line: a template that writes a setting the vendor documents
// for another firmware, or not at all, fails here.
func TestFilesUseOnlyTheirFirmwaresSettings(t *testing.T) {
	c, drivers := testDrivers(t)
	for vendor, names := range firmwareSettings {
		v := c.Vendor(vendor)
		for _, m := range v.Models {
			t.Run(m.ID, func(t *testing.T) {
				line := v.FirmwareLine(m.Firmware)
				if line == nil {
					t.Fatalf("%s names no firmware line", m.ID)
				}
				mac := macFor(vendor)
				p := richProfile(m, mac)
				d := drivers[vendor]
				trust := &PhoneTrust{HTTPS: true, SIP: true, Authorities: testAuthorities(t, 2), URL: "https://pbx.example.com/provisioning/7/TOKEN/" + AuthorityFile}
				for _, spec := range d.Files(m, mac) {
					r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac, Trust: trust})
					if err != nil {
						t.Fatalf("%s: %v", spec.Name, err)
					}
					seen := 0
					for _, name := range names(t, r.Body) {
						seen++
						if !line.Knows(name) {
							t.Errorf("%s writes %s, which firmware %s does not list (vendors/%s/firmware/%s.json)", spec.Name, name, line.Name, vendor, line.ID)
						}
					}
					// A placeholder may be empty; a configuration file holds
					// settings, or the reader reads nothing
					if seen == 0 && spec.Kind == FileConfig {
						t.Fatalf("%s: no setting read", spec.Name)
					}
				}
			})
		}
	}
}

// TestTheDocsListEveryModel compares docs/provisioning/<vendor>.md with
// the catalog: one file per vendor, nothing stale, no generated file left
// for a vendor that is gone.
func TestTheDocsListEveryModel(t *testing.T) {
	c, _ := testDrivers(t)
	dir := filepath.Join("..", "..", ModelsDocDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		// The call sandbox mounts neopbx-server alone; the go job runs it
		t.Skip("docs/provisioning is not beside neopbx-server here")
	}
	if err != nil {
		t.Fatal(err)
	}
	want := ModelsDocs(c)
	for name, body := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != body {
			t.Errorf("%s/%s is not the catalog's:\n%s\nrun in neopbx-server: go run ./cmd/phonedocs", ModelsDocDir, name, lineDiff(body, string(got)))
		}
	}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if _, ok := want[e.Name()]; !ok && err == nil && strings.HasPrefix(string(raw), ModelsDocMarker) {
			t.Errorf("%s/%s is a table of a vendor the catalog does not have", ModelsDocDir, e.Name())
		}
	}
	for _, v := range c.Vendors() {
		for _, m := range v.Models {
			if !strings.Contains(want[v.ID+".md"], "| "+m.Name+" | "+m.Family+" |") {
				t.Errorf("the table has no row for %s", m.ID)
			}
		}
	}
}

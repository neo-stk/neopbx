package provisioning

import (
	"bytes"
	"cmp"
	"crypto/x509"
	"embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// vendorFiles holds every vendor's data, templates and certificates.
//
//go:embed vendors
var vendorFiles embed.FS

// Vendor is one maker of phones, as vendors/<id>/vendor.json describes it.
type Vendor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Sources are the vendor documents the data and templates follow.
	Sources []Source `json:"sources"`
	// ClientCA names PEM files in the vendor's ca/ folder: the
	// authorities that sign the certificates the vendor builds into its
	// phones. Empty when the vendor documents none.
	ClientCA []string `json:"client_ca"`
	// CheckSync is the Event header of the SIP NOTIFY that makes a phone
	// fetch its files again, and of the one that reboots it.
	CheckSync struct {
		Resync string `json:"resync"`
		Reboot string `json:"reboot"`
	} `json:"check_sync"`
	// Redirect names the vendor's redirect service, "" for none.
	Redirect string `json:"redirect"`
	// PnP says whether the phones ask for their address with SIP PnP.
	PnP bool `json:"pnp"`
	// FirmwareHosts are the vendor's own download servers for its phones'
	// firmware, as its pages name them; empty when it names none.
	FirmwareHosts []string `json:"firmware_hosts"`
	// Unconfirmed are codes of what the vendor's documents leave open and a
	// real phone has to confirm (docs/provisioning.md, "What is not
	// confirmed"); the console says each in the person's language.
	Unconfirmed []string `json:"unconfirmed"`
	// Maps turn generic values into the vendor's: "language" ("de" to
	// "German"), "tones" (country to the vendor's tone set), and the
	// driver's own maps such as time zones.
	Maps   map[string]map[string]string `json:"maps"`
	Models []*Model                     `json:"models"`

	// authorities are the parsed ClientCA and pool holds the same, nil when
	// there is none.
	authorities []*x509.Certificate
	pool        *x509.CertPool
	// firmware holds vendors/<id>/firmware/*.json by file name.
	firmware map[string]*FirmwareLine
}

// FirmwareLine is one line of a vendor's firmware, as
// vendors/<vendor>/firmware/<id>.json describes it: the settings the
// vendor's parameter reference documents for it. A model names the line
// its files are written for, and a test fails when a file uses a setting
// outside it.
type FirmwareLine struct {
	ID string `json:"-"`
	// Name is the line as people know it ("10.1").
	Name string `json:"name"`
	// Sources are the documents that list the settings.
	Sources []Source `json:"sources"`
	// Settings are the setting names, in the form the vendor's files
	// carry them.
	Settings []string `json:"settings"`
}

// Source is a vendor document.
type Source struct {
	Title   string `json:"title"`
	Version string `json:"version"`
	URL     string `json:"url"`
}

// Model is one phone model with what it can do.
type Model struct {
	// ID is the catalog id, "<vendor>-<model>" in lower case.
	ID       string `json:"id"`
	VendorID string `json:"-"`
	// Name is the model as the vendor writes it ("T54W").
	Name string `json:"name"`
	// Family is the vendor's series ("T5").
	Family string `json:"family"`
	// UserAgentModel is the model as the phone names itself in its
	// User-Agent header.
	UserAgentModel string `json:"user_agent_model"`
	// Lines is how many SIP accounts the model holds.
	Lines int `json:"lines"`
	// LineKeys is how many programmable keys the phone itself has.
	LineKeys int `json:"line_keys"`
	// Expansion describes the expansion modules, nil for none.
	Expansion *Expansion `json:"expansion"`
	// DECTHandsets is the number of handsets a DECT base can pair.
	DECTHandsets int `json:"dect_handsets,omitempty"`
	// Codecs are the generic codec names the model supports.
	Codecs []string `json:"codecs"`
	// TLSVersions are the TLS versions the model speaks ("1.2", "1.3").
	TLSVersions []string `json:"tls_versions"`
	// SRTP says whether the model encrypts audio with SDES-SRTP.
	SRTP bool `json:"srtp"`
	// MinFirmware is the oldest firmware that fetches its files from
	// NeoPBX: TLS 1.2 with the ECDHE cipher suites the phones' listener
	// offers. Empty when every firmware of the model does.
	MinFirmware string `json:"min_firmware,omitempty"`
	// Vars are values the vendor's templates and driver need, such as the
	// common file's name.
	Vars map[string]string `json:"vars"`
	// Firmware names the firmware line the files are written for
	// (vendors/<vendor>/firmware/<firmware>.json); "" for a vendor
	// without lines yet.
	Firmware string `json:"firmware,omitempty"`
	// TestedFirmware is the firmware a real phone of the model ran when
	// NeoPBX provisioned it, registered and called; "" while the model is
	// built from the vendor's documents alone.
	TestedFirmware string `json:"tested_firmware,omitempty"`
	// UserAgentAlso are other names the model may give itself, where the
	// vendor's documents show the name of a sister model alone.
	UserAgentAlso []string `json:"user_agent_also,omitempty"`
	// HandsetIPUI: the base takes its handsets in by their IPUI, which
	// NeoPBX writes into its file.
	HandsetIPUI bool `json:"handset_ipui,omitempty"`
}

// NamesItself reports whether a User-Agent's model is this one's.
func (m *Model) NamesItself(model string) bool {
	return strings.EqualFold(model, m.UserAgentModel) || slices.ContainsFunc(m.UserAgentAlso, func(n string) bool { return strings.EqualFold(n, model) })
}

// Expansion describes a model's expansion modules.
type Expansion struct {
	// Name is the module's name ("EXP50").
	Name string `json:"name"`
	// Modules is how many the phone takes.
	Modules int `json:"modules"`
	// Keys is the number of keys on one module.
	Keys int `json:"keys"`
	// FirstIndex is the vendor's own index of the first key of module 1,
	// for vendors that number all keys in one range (Snom); 0 otherwise.
	FirstIndex int `json:"first_index"`
}

// KeyCapacity is how many keys a profile may set: the phone's own keys
// and the keys of every expansion module.
func (m *Model) KeyCapacity() int {
	n := m.LineKeys
	if m.Expansion != nil {
		n += m.Expansion.Modules * m.Expansion.Keys
	}
	return n
}

// FirmwareTooOld reports whether a phone of the model that names the
// firmware fw in its User-Agent cannot fetch from NeoPBX: the version is
// older than MinFirmware. An unknown version is not too old.
func (m *Model) FirmwareTooOld(fw string) bool {
	if m.MinFirmware == "" || fw == "" {
		return false
	}
	return compareVersions(fw, m.MinFirmware) < 0
}

// compareVersions compares dotted version numbers part by part, as
// numbers; a missing part counts as 0.
func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	return 0
}

// SharesSIPSettings reports a DECT base with one transport, SRTP setting
// and codec list for all its handsets (Grandstream DP750 and DP752); the
// others take them per account.
func (m *Model) SharesSIPSettings() bool { return m.Family == "DP75x" }

// Supports reports whether the model has the codec.
func (m *Model) Supports(codec string) bool { return contains(m.Codecs, codec) }

// Catalog is every vendor and model NeoPBX provisions.
type Catalog struct {
	vendors []*Vendor
	byID    map[string]*Vendor
	models  map[string]*Model
}

var (
	modelIDPattern  = regexp.MustCompile(`^[a-z0-9]+-[a-z0-9]+$`)
	firmwarePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)
)

// UnconfirmedCodes are the codes a vendor's "unconfirmed" may list. The
// console has a sentence for each (web-ui/src/lib/phones/phones.ts), so a
// new code needs a sentence there in every language.
var UnconfirmedCodes = []string{
	"user_agent_mac", "bootstrap_reboot", "device_ca_missing", "self_signed_trust", "redirect_answers",
	"pnp_next_to_asterisk", "user_agent_firmware", "device_certificate_mac", "phonebook_paging",
	"sha1_certificates", "redirect_not_built", "user_agent_form", "common_files", "notify_events",
	"first_contact_switch", "notify_auth", "redirect_partner", "tls_versions",
}

// LoadCatalog reads every vendors/<id>/vendor.json.
func LoadCatalog() (*Catalog, error) { return loadCatalog(vendorFiles) }

func loadCatalog(fsys fs.FS) (*Catalog, error) {
	dirs, err := fs.ReadDir(fsys, "vendors")
	if err != nil {
		return nil, err
	}
	c := &Catalog{byID: map[string]*Vendor{}, models: map[string]*Model{}}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		raw, err := fs.ReadFile(fsys, path.Join("vendors", d.Name(), "vendor.json"))
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var v Vendor
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("vendors/%s/vendor.json: %w", d.Name(), err)
		}
		if v.ID != d.Name() {
			return nil, fmt.Errorf("vendors/%s/vendor.json: id %q is not the folder's name", d.Name(), v.ID)
		}
		if len(v.Sources) == 0 {
			return nil, fmt.Errorf("vendor %s names no source", v.ID)
		}
		for _, code := range v.Unconfirmed {
			if !contains(UnconfirmedCodes, code) {
				return nil, fmt.Errorf("vendor %s: %q is not an unconfirmed code the console knows (UnconfirmedCodes)", v.ID, code)
			}
		}
		for _, name := range v.ClientCA {
			pemBytes, err := fs.ReadFile(fsys, path.Join("vendors", v.ID, "ca", name))
			if err != nil {
				return nil, fmt.Errorf("vendor %s: %w", v.ID, err)
			}
			list, err := parseAuthorities(pemBytes)
			if err != nil {
				return nil, fmt.Errorf("vendor %s, ca/%s: %w", v.ID, name, err)
			}
			v.UseClientCA(append(v.authorities, list...)...)
		}
		if v.firmware, err = loadFirmware(fsys, v.ID); err != nil {
			return nil, err
		}
		for _, m := range v.Models {
			m.VendorID = v.ID
			if m.Firmware != "" && v.firmware[m.Firmware] == nil {
				return nil, fmt.Errorf("model %s: firmware %q has no vendors/%s/firmware/%s.json", m.ID, m.Firmware, v.ID, m.Firmware)
			}
			if !modelIDPattern.MatchString(m.ID) || m.ID[:len(v.ID)+1] != v.ID+"-" {
				return nil, fmt.Errorf("vendor %s: model id %q must be %s-<model> in lower case", v.ID, m.ID, v.ID)
			}
			if c.models[m.ID] != nil {
				return nil, fmt.Errorf("model %s is listed twice", m.ID)
			}
			if m.Lines < 1 || m.LineKeys < 0 || m.UserAgentModel == "" || len(m.Codecs) == 0 || len(m.TLSVersions) == 0 {
				return nil, fmt.Errorf("model %s: lines, user_agent_model, codecs and tls_versions are required", m.ID)
			}
			if m.MinFirmware != "" && !firmwarePattern.MatchString(m.MinFirmware) {
				return nil, fmt.Errorf("model %s: min_firmware %q is not a dotted version", m.ID, m.MinFirmware)
			}
			for _, codec := range m.Codecs {
				if !contains(KnownCodecs, codec) {
					return nil, fmt.Errorf("model %s: codec %q is not one NeoPBX knows", m.ID, codec)
				}
			}
			c.models[m.ID] = m
		}
		c.vendors = append(c.vendors, &v)
		c.byID[v.ID] = &v
	}
	sort.Slice(c.vendors, func(i, j int) bool { return c.vendors[i].ID < c.vendors[j].ID })
	return c, nil
}

// loadFirmware reads vendors/<vendor>/firmware/*.json; a vendor without
// the folder has no lines.
func loadFirmware(fsys fs.FS, vendor string) (map[string]*FirmwareLine, error) {
	names, err := fs.Glob(fsys, path.Join("vendors", vendor, "firmware", "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]*FirmwareLine{}
	for _, name := range names {
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var f FirmwareLine
		if err := dec.Decode(&f); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if f.Name == "" || len(f.Sources) == 0 || len(f.Settings) == 0 {
			return nil, fmt.Errorf("%s: name, sources and settings are required", name)
		}
		if !sort.StringsAreSorted(f.Settings) {
			return nil, fmt.Errorf("%s: settings must be sorted", name)
		}
		f.ID = strings.TrimSuffix(path.Base(name), ".json")
		out[f.ID] = &f
	}
	return out, nil
}

// parseAuthorities reads every certificate of a PEM file. A certificate
// signed with SHA-1 is skipped: Go refuses such signatures in a chain, so
// it could never verify a phone.
func parseAuthorities(data []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		if cert.SignatureAlgorithm == x509.SHA1WithRSA || cert.SignatureAlgorithm == x509.ECDSAWithSHA1 {
			continue
		}
		out = append(out, cert)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no usable certificate")
	}
	return out, nil
}

// Vendors lists the vendors by id.
func (c *Catalog) Vendors() []*Vendor { return c.vendors }

// Vendor returns a vendor, nil for an unknown id.
func (c *Catalog) Vendor(id string) *Vendor { return c.byID[id] }

// Model returns a model, nil for an unknown id.
func (c *Catalog) Model(id string) *Model { return c.models[id] }

// UseClientCA replaces the vendor's certificate authority for device
// certificates. The end-to-end tests use it to let a test CA stand in for
// the vendor's, which signs real phones only.
func (v *Vendor) UseClientCA(authorities ...*x509.Certificate) {
	v.authorities, v.pool = authorities, x509.NewCertPool()
	for _, c := range authorities {
		v.pool.AddCert(c)
	}
}

// ClientCAEnds is until when NeoPBX can check certificates of the vendor's
// devices, the zero time without an authority: when the last of the authorities
// that sign devices ends. The vendor's next one counts from the day it is
// shipped, next to the one before it. An authority above another one does not
// count, since each is trusted by itself.
func (v *Vendor) ClientCAEnds() time.Time {
	same := func(a, b *x509.Certificate) bool {
		return bytes.Equal(a.RawSubject, b.RawSubject) && bytes.Equal(a.RawSubjectPublicKeyInfo, b.RawSubjectPublicKeyInfo)
	}
	var last time.Time
	for _, c := range v.authorities {
		above := slices.ContainsFunc(v.authorities, func(o *x509.Certificate) bool {
			return !same(c, o) && bytes.Equal(o.RawIssuer, c.RawSubject) && o.CheckSignatureFrom(c) == nil
		})
		if !above && c.NotAfter.After(last) {
			last = c.NotAfter
		}
	}
	return last
}

// HasClientCA reports whether the vendor's phones can prove who they are
// with a certificate NeoPBX can check.
func (v *Vendor) HasClientCA() bool { return v.pool != nil }

// FirmwareLine returns one of the vendor's firmware lines, nil for an
// unknown id.
func (v *Vendor) FirmwareLine(id string) *FirmwareLine { return v.firmware[id] }

// Knows reports whether the line documents a setting.
func (f *FirmwareLine) Knows(setting string) bool {
	i := sort.SearchStrings(f.Settings, setting)
	return i < len(f.Settings) && f.Settings[i] == setting
}

// Map looks a generic value up in one of the vendor's maps.
func (v *Vendor) Map(name, key string) (string, bool) {
	val, ok := v.Maps[name][key]
	return val, ok
}

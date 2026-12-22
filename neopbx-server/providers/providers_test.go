package providers

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func accountInput() Inputs {
	return Inputs{
		ID: "sample1", Login: "0123456789", AuthLogin: "0123456789@example.invalid",
		Password: "example-password", Numbers: []string{"+49 30 23125100"},
		Host: "registrar.example.invalid", Proxy: "proxy.example.invalid", Domain: "sip.example.invalid",
	}
}

func TestEmbeddedTemplates(t *testing.T) {
	files, err := fs.Glob(templates, "templates/*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no embedded templates")
	}
	catalog, err := List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != len(files) {
		t.Fatalf("List returned %d products for %d files", len(catalog), len(files))
	}
	ids := map[string]bool{}
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			data, err := templates.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			template, err := Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			if ids[template.ID] {
				t.Fatalf("duplicate template ID %s", template.ID)
			}
			ids[template.ID] = true
			got, err := Get(template.ID)
			if err != nil || got.Country != template.Country {
				t.Fatalf("Get(%q): %v", template.ID, err)
			}
		})
	}
}

// asteriskConfig is the image's Asterisk configuration a converted trunk
// has to pass.
func asteriskConfig(t *testing.T) astconf.Config {
	t.Helper()
	f, err := os.Open("../../docker/asterisk/modules.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	modules, err := astconf.ParseModuleList(f)
	if err != nil {
		t.Fatal(err)
	}
	cfg := astconf.Defaults()
	cfg.Modules = modules
	cfg.System.ARIPassword = "test-ari-password"
	cfg.System.TLS.Enabled = true
	cfg.System.TLSCertFile = "/etc/asterisk/example-cert.pem"
	cfg.System.TLSKeyFile = "/etc/asterisk/example-key.pem"
	return cfg
}

func TestEveryVariantConvertsForAsterisk(t *testing.T) {
	cfg := asteriskConfig(t)
	// Lines to an IPv6 proxy need SIP over IPv6 (TestAnIPv6HostConvertsForAsterisk).
	cfg.System.IPv6Address = "::"
	templates, err := List("")
	if err != nil {
		t.Fatal(err)
	}
	for _, template := range templates {
		for _, variant := range template.Variants {
			for _, transport := range variant.Transports {
				t.Run(template.ID+"/"+variant.ID+"/"+transport.Protocol, func(t *testing.T) {
					in := accountInput()
					in.Variant, in.Transport = variant.ID, transport.Protocol
					trunk, unsupported, err := template.ToTrunk(in)
					if err != nil {
						t.Fatal(err)
					}
					cfg.Trunks = []astconf.Trunk{trunk}
					if err := astconf.Validate(cfg); err != nil {
						t.Fatal(err)
					}
					if trunk.Mode != astconf.TrunkMode(variant.Mode) || trunk.Transport != astconf.Transport(transport.Protocol) ||
						!slices.Equal(trunk.DIDs, []string{"+493023125100"}) {
						t.Fatalf("wrong mode, transport or DID: %s %s %v", trunk.Mode, trunk.Transport, trunk.DIDs)
					}
					if !slices.IsSorted(unsupported) || len(slices.Compact(slices.Clone(unsupported))) != len(unsupported) {
						t.Fatalf("unsupported settings are not sorted and unique: %v", unsupported)
					}
				})
			}
		}
	}
}

const testTemplate = `{
  "format": 1,
  "id": "test-provider",
  "country": "DE",
  "provider": "Example provider",
  "product": "Trunk",
  "sources": [{"url":"https://example.invalid/settings","read_date":"2026-12-05"}],
  "variants": [{
    "id": "fixed-ip",
    "mode": "address",
    "peer": {"host":"peer.example.net"},
    "transports": [{"protocol":"tcp"}],
    "media": {"codecs":["alaw"],"codec_order":"listed"},
    "fields": [{"id":"numbers","label_key":"providers.fields.numbers","required":true}],
    "citations": {
      "/mode":["https://example.invalid/settings"],
      "/peer":["https://example.invalid/settings"],
      "/transports":["https://example.invalid/settings"],
      "/media":["https://example.invalid/settings"]
    },
    "unknown": []
  }]
}`

func TestDecodeRefusesBrokenTemplates(t *testing.T) {
	if _, err := Decode([]byte(testTemplate)); err != nil {
		t.Fatalf("test fixture must be valid: %v", err)
	}
	for _, tc := range []struct {
		name, from, to, want string
	}{
		{"unknown field", `"host":"peer.example.net"`, `"host":"peer.example.net","address":"other.example.invalid"`, "unknown field address"},
		{"missing source list", `"sources": [{"url":"https://example.invalid/settings","read_date":"2026-12-05"}],`, "", "missing required field sources"},
		{"missing source for setting", `"/peer":["https://example.invalid/settings"],`, "", "missing source for /peer/host"},
		{"uncatalogued source", `"/peer":["https://example.invalid/settings"]`, `"/peer":["https://example.invalid/another-guide"]`, "missing from sources"},
		{"bad peer host", "peer.example.net", "sip://peer.example.net:5060", "does not match"},
		{"bad date", "2026-12-05", "2026-02-31", "expected a calendar date"},
		{"bad URL", "https://example.invalid/settings", "https:///settings", "expected a public HTTP(S) URL"},
		{"unknown path typo", `"unknown": []`, `"unknown": ["/typo"]`, "unknown entry must name an omitted setting"},
		{"unknown enum", `"protocol":"tcp"`, `"protocol":"ws"`, "unknown value"},
		{"duplicate property", `"protocol":"tcp"`, `"protocol":"udp","protocol":"tcp"`, "duplicate field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.ReplaceAll(testTemplate, tc.from, tc.to)
			if broken == testTemplate {
				t.Fatal("test did not change the fixture")
			}
			checkError(t, broken, tc.want)
		})
	}
	checkError(t, testTemplate+" {}", "exactly one")
}

func checkError(t *testing.T, data, want string) {
	t.Helper()
	_, err := Decode([]byte(data))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Decode error = %v, want %q", err, want)
	}
}

func TestCatalogRejectsDuplicateIDsAcrossCountries(t *testing.T) {
	tests := fstest.MapFS{
		"templates/de/test-provider.json": {Data: []byte(testTemplate)},
		"templates/fr/test-provider.json": {Data: []byte(strings.Replace(testTemplate, `"DE"`, `"FR"`, 1))},
	}
	if _, err := loadCatalog(tests); err == nil || !strings.Contains(err.Error(), "id already used") {
		t.Fatalf("expected duplicate ID error, got %v", err)
	}
}

func TestListByCountryAndGetReturnIndependentValues(t *testing.T) {
	catalog, err := List("de")
	if err != nil || len(catalog) == 0 {
		t.Fatalf("List(de): %v", err)
	}
	for _, template := range catalog {
		if template.Country != "DE" {
			t.Fatalf("unexpected country %q", template.Country)
		}
	}
	i := slices.IndexFunc(catalog, func(t Template) bool { return len(t.Variants[0].Media.Codecs) > 0 })
	id := catalog[i].ID
	catalog[i].Variants[0].Media.Codecs[0] = "changed"
	reloaded, err := Get(id)
	if err != nil || reloaded.Variants[0].Media.Codecs[0] == "changed" {
		t.Fatalf("Get returned mutated catalog data: %v", err)
	}
	if _, err := Get("missing-product"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Get missing product: %v", err)
	}
	if catalog, err := List("ZZ"); len(catalog) != 0 || err != nil {
		t.Fatalf("List for an uncovered country: %d results, %v", len(catalog), err)
	}
}

func TestToTrunkKeepsSRVAndReportsMissingSettings(t *testing.T) {
	plusnet, err := Get("plusnet-ipfonie-extended-connect")
	if err != nil {
		t.Fatal(err)
	}
	in := accountInput()
	in.Variant = "registration-tls"
	trunk, unsupported, err := plusnet.ToTrunk(in)
	if err != nil {
		t.Fatal(err)
	}
	if trunk.Host != "secure-sipconnect.ipfonie.de" || trunk.Port != 0 || !trunk.SRTP ||
		trunk.Username != "+493023125100" || trunk.AuthUsername != in.Login || !trunk.SendPAI {
		t.Fatal("incorrect host, port, encryption or authentication for Plusnet TLS")
	}
	if len(unsupported) != 0 {
		t.Fatalf("Plusnet TLS has settings NeoPBX cannot apply: %v", unsupported)
	}

	sipgate, err := Get("sipgate-cloud-phone")
	if err != nil {
		t.Fatal(err)
	}
	in = accountInput()
	for _, protocol := range []string{"udp", "tls"} {
		in.Transport = protocol
		trunk, unsupported, err = sipgate.ToTrunk(in)
		if err != nil || len(unsupported) != 0 || (trunk.OutboundProxy != "") != (protocol == "tls") {
			t.Fatalf("sipgate %s proxy %q: %v, %v", protocol, trunk.OutboundProxy, unsupported, err)
		}
	}
}

// TestPlusnetAndTelekomTemplatesHaveNoGaps: every variant of the Plusnet
// and Telekom templates converts without a setting left over, and only
// Telekom's RFC 6140 variant registers a whole block of numbers.
func TestPlusnetAndTelekomTemplatesHaveNoGaps(t *testing.T) {
	catalog, err := List("DE")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, template := range catalog {
		if !strings.HasPrefix(template.ID, "plusnet-") && !strings.HasPrefix(template.ID, "telekom-") {
			continue
		}
		for _, variant := range template.Variants {
			for _, transport := range variant.Transports {
				in := accountInput()
				in.Variant, in.Transport = variant.ID, transport.Protocol
				trunk, unsupported, err := template.ToTrunk(in)
				if err != nil {
					t.Fatal(err)
				}
				n++
				if len(unsupported) != 0 {
					t.Errorf("%s/%s/%s: unsupported %v", template.ID, variant.ID, transport.Protocol, unsupported)
				}
				if bulk := variant.ID == "bulk-registration"; trunk.BulkRegistration != bulk {
					t.Errorf("%s/%s/%s: registers a block of numbers: %v, want %v", template.ID, variant.ID, transport.Protocol, trunk.BulkRegistration, bulk)
				}
			}
		}
	}
	if n < 10 {
		t.Fatalf("only %d Plusnet and Telekom variants", n)
	}
}

// TestGermanTemplatesFollowTheirGuides holds what decides whether a call
// shows the right number and finds its extension at the providers whose
// templates were compared with their guides (#106): Placetel shows the
// number from P-Preferred-Identity, fonial names the dialled number in To
// and takes numbers as E.164, and M-net needs a proxy only from an
// account's second line on.
func TestGermanTemplatesFollowTheirGuides(t *testing.T) {
	convert := func(id, proxy string) (astconf.Trunk, Profile) {
		t.Helper()
		tpl, err := Get(id)
		if err != nil {
			t.Fatal(err)
		}
		in := accountInput()
		in.Proxy, in.Transport = proxy, ""
		trunk, _, err := tpl.ToTrunk(in)
		if err != nil {
			t.Fatal(err)
		}
		p, err := tpl.Profile("")
		if err != nil {
			t.Fatal(err)
		}
		return trunk, p
	}
	trunk, p := convert("placetel-sip-trunking", "")
	if !trunk.SendPPI || trunk.SendPAI || !trunk.CarriesCallerID() || p.CallerIDFormat != numbering.FormatNational || !p.HidesOnPrivacy || p.AnonymousFrom {
		t.Errorf("Placetel: PPI %v, PAI %v, profile %+v", trunk.SendPPI, trunk.SendPAI, p)
	}
	trunk, p = convert("fonial-trunking", "")
	if p.InboundSource != "to" || p.FromFormat != numbering.FormatE164 || p.DialFormat != numbering.FormatE164 ||
		trunk.OutboundProxy != "proxy01.sip.plusnet.de" || trunk.OutboundProxyPort != 0 || trunk.Codecs[0] != "g722" {
		t.Errorf("fonial: trunk %+v, profile %+v", trunk, p)
	}
	if trunk, _ = convert("mnet-sip-trunk-basic", ""); trunk.OutboundProxy != "" || trunk.OutboundProxyPort != 0 || trunk.Transport != astconf.TransportUDP {
		t.Errorf("M-net's first account: %+v", trunk)
	}
	if trunk, _ = convert("mnet-sip-trunk-basic", "business02.mnet-voip.de"); trunk.OutboundProxy != "business02.mnet-voip.de" {
		t.Errorf("M-net's second account: %+v", trunk)
	}
}

// TestTelekomTrunkTakesItsProxyTimersAndProfile checks the fields the
// converter fills for DeutschlandLAN and CompanyFlex.
func TestTelekomTrunkTakesItsProxyTimersAndProfile(t *testing.T) {
	lan, err := Get("telekom-deutschlandlan")
	if err != nil {
		t.Fatal(err)
	}
	in := accountInput()
	in.Variant, in.Transport = "registration", "tls"
	trunk, _, err := lan.ToTrunk(in)
	if err != nil {
		t.Fatal(err)
	}
	if trunk.OutboundProxy != "reg.sip-trunk.telekom.de" || trunk.OutboundProxyPort != 0 || trunk.Port != 0 ||
		!trunk.SRTP || !trunk.T38 || trunk.KeepAliveSeconds != 120 || trunk.QualifySeconds != -1 || !trunk.SendPAI ||
		trunk.FromDomain != "sip-trunk.telekom.de" {
		t.Fatalf("DeutschlandLAN trunk: %+v", trunk)
	}
	p, err := lan.Profile("registration")
	if err != nil {
		t.Fatal(err)
	}
	if p.NetworkHeader != HeaderPAI || p.CallerIDFormat != "e164" || p.DialFormat != "e164" || p.InboundSource != "header" ||
		p.InboundHeader != "P-Called-Party-ID" || !p.PrivacyID || !p.AnonymousFrom || !slices.Equal(p.EmergencyNumbers, []string{"110", "112"}) {
		t.Fatalf("DeutschlandLAN profile: %+v", p)
	}
	flex, err := Get("telekom-companyflex")
	if err != nil {
		t.Fatal(err)
	}
	in = accountInput()
	trunk, _, err = flex.ToTrunk(in)
	if err != nil {
		t.Fatal(err)
	}
	if trunk.OutboundProxy != in.Proxy || trunk.KeepAliveSeconds != 30 || trunk.RegistrationSeconds != 600 {
		t.Fatalf("CompanyFlex trunk: %+v", trunk)
	}
	fixed, _, err := lan.ToTrunk(Inputs{ID: "x1", Variant: "fixed-ip", Transport: "tcp", Numbers: []string{"+493023125100"}})
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Mode != "address" || fixed.Host != "stat.sip-trunk.telekom.de" || fixed.Port != 0 || fixed.OutboundProxy != "stat.sip-trunk.telekom.de" {
		t.Fatalf("fixed-ip: %+v", fixed)
	}
	basic, err := Get("plusnet-ipfonie-basic")
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := basic.Profile(""); p.NetworkHeader != HeaderPAI || p.CallerIDFormat != "national" || len(p.Notes) == 0 {
		t.Fatalf("Plusnet Basic profile: %+v", p)
	}
}

// DeutschlandLAN registers the registration number from the Telefoniecenter,
// which is a block prefix and not one of the trunk's DIDs.
func TestDeutschlandLANRegistersTheRegistrationNumber(t *testing.T) {
	template, err := Get("telekom-deutschlandlan")
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"registration", "bulk-registration"} {
		in := accountInput()
		in.Variant, in.Transport = variant, "tls"
		in.Login = "+4930231251"
		trunk, _, err := template.ToTrunk(in)
		if err != nil {
			t.Fatal(err)
		}
		if trunk.Username != in.Login || trunk.AuthUsername != in.AuthLogin || slices.Contains(trunk.DIDs, trunk.Username) {
			t.Fatalf("%s: username %q, auth username %q, DIDs %v", variant, trunk.Username, trunk.AuthUsername, trunk.DIDs)
		}
	}
}

func TestToTrunkRejectsBadAccountInputs(t *testing.T) {
	template, err := Get("plusnet-ipfonie-extended")
	if err != nil {
		t.Fatal(err)
	}
	in := accountInput()
	in.Numbers = []string{"+49 30 23125100", "+493023125100"}
	if _, _, err := template.ToTrunk(in); err == nil || !strings.Contains(err.Error(), "unique") {
		t.Fatalf("expected a duplicate number error, got %v", err)
	}
	in = accountInput()
	in.Password = "secret\nwith a line break"
	if _, _, err := template.ToTrunk(in); err == nil || !strings.Contains(err.Error(), "invalid SIP password") {
		t.Fatal("expected invalid password error")
	}
}

func TestTemplateCanRoundTripJSON(t *testing.T) {
	template, err := Decode([]byte(testTemplate))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(template)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(encoded); err != nil {
		t.Fatal(err)
	}
}

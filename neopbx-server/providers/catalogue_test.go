package providers

import (
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// A second variant of the fixture's mode, for the label checks.
const secondVariant = `,{
    "id": "fixed-ip-tls",
    "mode": "address",
    "peer": {"host":"peer.example.net"},
    "transports": [{"protocol":"tls"}],
    "media": {"codecs":["alaw"],"codec_order":"listed"},
    "fields": [{"id":"numbers","label_key":"providers.fields.numbers","required":true}],
    "citations": {
      "/mode":["https://example.invalid/settings"],
      "/peer":["https://example.invalid/settings"],
      "/transports":["https://example.invalid/settings"],
      "/media":["https://example.invalid/settings"]
    },
    "unknown": []
  }]`

func TestVariantsOfOneModeAreNamedApart(t *testing.T) {
	two := strings.Replace(testTemplate, "\n  }]", "\n  }"+secondVariant, 1)
	checkError(t, two, "variants of the same mode need a label_key")
	labelled := strings.Replace(two, `"id": "fixed-ip",`, `"id": "fixed-ip", "label_key": "providers.variants.unencrypted",`, 1)
	checkError(t, labelled, "variants of the same mode need a label_key")
	labelled = strings.Replace(labelled, `"id": "fixed-ip-tls",`, `"id": "fixed-ip-tls", "label_key": "providers.variants.unencrypted",`, 1)
	checkError(t, labelled, "label_key already names variant fixed-ip")
	labelled = strings.Replace(labelled, `"id": "fixed-ip-tls", "label_key": "providers.variants.unencrypted"`, `"id": "fixed-ip-tls", "label_key": "providers.variants.encrypted"`, 1)
	if _, err := Decode([]byte(labelled)); err != nil {
		t.Fatalf("two labelled variants: %v", err)
	}
	checkError(t, strings.Replace(labelled, "providers.variants.encrypted", "providers.fields.numbers", 1), "does not match")
}

func TestPublishedHostsHaveTheShapeOfAHost(t *testing.T) {
	for _, host := range []string{"XXXX.voip.provider.de", "sip", "sip.provider.123", "10.1.2.3", "192.168.222.1", "pbx.local", "registrar.invalid"} {
		t.Run(host, func(t *testing.T) {
			checkError(t, strings.Replace(testTemplate, `"host":"peer.example.net"`, `"host":"`+host+`"`, 1), "peer")
		})
	}
	for _, host := range []string{"213.146.230.50", "sip.provider.de"} {
		t.Run(host, func(t *testing.T) {
			if _, err := Decode([]byte(strings.Replace(testTemplate, `"host":"peer.example.net"`, `"host":"`+host+`"`, 1))); err != nil {
				t.Fatalf("Decode(%s) = %v", host, err)
			}
		})
	}
	// A placeholder in a transport's host counts too.
	checkError(t, strings.Replace(testTemplate, `"transports": [{"protocol":"tcp"}]`, `"transports": [{"protocol":"tcp","host":"xxx.provider.de"}]`, 1), "transport host")
}

func TestOneLoginPerNumberIsForRegistrations(t *testing.T) {
	perNumber := strings.Replace(testTemplate, `"mode": "address",`, `"mode": "address", "login_per_number": true,`, 1)
	perNumber = strings.Replace(perNumber, `"/mode":[`, `"/login_per_number":["https://example.invalid/settings"], "/mode":[`, 1)
	checkError(t, perNumber, "login_per_number needs the register mode")
	perField := strings.Replace(testTemplate, `"required":true}]`, `"required":true,"per_number":true}]`, 1)
	checkError(t, perField, "per_number needs login_per_number or login_per_block")
	perBlock := strings.Replace(testTemplate, `"mode": "address",`, `"mode": "register", "login_per_block": true,`, 1)
	perBlock = strings.Replace(perBlock, `"/mode":[`, `"/login_per_block":["https://example.invalid/settings"], "/mode":[`, 1)
	checkError(t, perBlock, "a login field with per_number")
}

func TestCatalogNamesAreUnambiguous(t *testing.T) {
	with := func(id, provider, product, aliases string) []byte {
		s := strings.Replace(testTemplate, `"id": "test-provider"`, `"id": "`+id+`"`, 1)
		s = strings.Replace(s, `"provider": "Example provider"`, `"provider": "`+provider+`"`, 1)
		s = strings.Replace(s, `"product": "Trunk",`, `"product": "`+product+`",`+aliases, 1)
		return []byte(s)
	}
	load := func(files map[string][]byte) error {
		fsys := fstest.MapFS{}
		for name, data := range files {
			fsys[name] = &fstest.MapFile{Data: data}
		}
		_, err := loadCatalog(fsys)
		return err
	}
	ok := map[string][]byte{
		"templates/de/a-trunk.json": with("a-trunk", "Alpha Telecom", "Trunk", ` "aliases": ["Alpha"],`),
		"templates/de/a-line.json":  with("a-line", "Alpha Telecom", "Line", ` "aliases": ["Alpha", "Alpha Line"],`),
		"templates/de/b-trunk.json": with("b-trunk", "Beta Net", "Trunk", ""),
	}
	if err := load(ok); err != nil {
		t.Fatalf("a catalogue whose names are unambiguous: %v", err)
	}
	for name, tc := range map[string]struct {
		file string
		data []byte
		want string
	}{
		"same provider and product": {"templates/de/c.json", with("c", "alpha  telecom", "TRUNK", ""), "already in"},
		"alias of another provider": {"templates/de/c.json", with("c", "Gamma", "Trunk", ` "aliases": ["Alpha"],`), `alias "Alpha" already names alpha telecom`},
		"alias that is a provider":  {"templates/de/c.json", with("c", "Gamma", "Trunk", ` "aliases": ["Beta Net"],`), "is the name of beta net"},
		"provider that is an alias": {"templates/de/c.json", with("c", "Alpha Line", "Trunk", ""), "is an alias of alpha telecom"},
		"alias repeats the name":    {"templates/de/c.json", with("c", "Gamma", "Trunk", ` "aliases": ["GAMMA"],`), "repeats the provider name"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string][]byte{tc.file: tc.data}
			for k, v := range ok {
				files[k] = v
			}
			if err := load(files); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadCatalog = %v, want %q", err, tc.want)
			}
		})
	}
	// Another country may use the same names.
	files := map[string][]byte{"templates/at/c.json": []byte(strings.Replace(string(with("c", "Gamma", "Trunk", ` "aliases": ["Alpha"],`)), `"DE"`, `"AT"`, 1))}
	for k, v := range ok {
		files[k] = v
	}
	if err := load(files); err != nil {
		t.Fatalf("the same alias in another country: %v", err)
	}
}

func TestDocsListEveryTemplate(t *testing.T) {
	path := filepath.Join("..", "..", filepath.FromSlash(DocsPath))
	page, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	generated, err := CatalogueMarkdown()
	if err != nil {
		t.Fatal(err)
	}
	want, err := ReplaceCatalogue(string(page), generated)
	if err != nil {
		t.Fatal(err)
	}
	if want != string(page) {
		t.Fatalf("%s does not list the templates as they are: run go run ./cmd/repotool provider-docs --write in neopbx-server", DocsPath)
	}
	list, _ := List("")
	for _, tpl := range list {
		if !strings.Contains(generated, "`"+tpl.ID+"`") {
			t.Errorf("the generated list leaves out %s", tpl.ID)
		}
	}
	if _, err := ReplaceCatalogue("no marks", generated); err == nil {
		t.Fatal("a page without the marks must fail")
	}
}

func TestSourceURLsAreEverySourceOnce(t *testing.T) {
	urls, err := SourceURLs()
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, u := range urls {
		if set[u] {
			t.Fatalf("%s twice", u)
		}
		set[u] = true
	}
	list, _ := List("")
	for _, tpl := range list {
		for _, s := range tpl.Sources {
			if !set[s.URL] {
				t.Errorf("%s: source %s is not checked", tpl.ID, s.URL)
			}
		}
	}
}

func TestUnpublishedCodecsTakeTheGenericPair(t *testing.T) {
	noCodecs := strings.Replace(testTemplate, `"media": {"codecs":["alaw"],"codec_order":"listed"},`, `"media": {},`, 1)
	noCodecs = strings.Replace(noCodecs, `      "/media":["https://example.invalid/settings"]`+"\n", "", 1)
	noCodecs = strings.Replace(noCodecs, `"/transports":["https://example.invalid/settings"],`, `"/transports":["https://example.invalid/settings"]`, 1)
	checkError(t, noCodecs, "or /media/codecs in unknown")
	known := strings.Replace(noCodecs, `"unknown": []`, `"unknown": ["/media/codecs"]`, 1)
	tpl, err := Decode([]byte(known))
	if err != nil {
		t.Fatalf("a template whose codecs are unknown: %v", err)
	}
	in := accountInput()
	trunk, unsupported, err := tpl.ToTrunk(in)
	if err != nil || len(unsupported) != 0 {
		t.Fatalf("ToTrunk: %v %v", err, unsupported)
	}
	if strings.Join(trunk.Codecs, ",") != "alaw,ulaw" {
		t.Fatalf("codecs %v, want the generic pair", trunk.Codecs)
	}
	checkError(t, strings.Replace(testTemplate, `"unknown": []`, `"unknown": ["/media/codecs"]`, 1), "or /media/codecs in unknown")
}

func TestALoginIsWrittenAsTheProviderWantsIt(t *testing.T) {
	reg := strings.Replace(testTemplate, `"mode": "address",
    "peer": {"host":"peer.example.net"},`, `"mode": "register",
    "registrar": {"host":"peer.example.net"},
    "auth": {"username": {"input":"primary_number","format":"national"}},`, 1)
	reg = strings.Replace(reg, `"/peer":["https://example.invalid/settings"],`, `"/registrar":["https://example.invalid/settings"], "/auth":["https://example.invalid/settings"],`, 1)
	reg = strings.Replace(reg, `"fields": [{"id":"numbers","label_key":"providers.fields.numbers","required":true}]`,
		`"fields": [{"id":"password","label_key":"providers.fields.sip_password","required":true},{"id":"numbers","label_key":"providers.fields.numbers","required":true}]`, 1)
	tpl, err := Decode([]byte(reg))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	trunk, _, err := tpl.ToTrunk(accountInput())
	if err != nil {
		t.Fatal(err)
	}
	if trunk.Username != "03023125100" {
		t.Fatalf("username %q, want 03023125100", trunk.Username)
	}
	checkError(t, strings.Replace(reg, `"country": "DE"`, `"country": "SE"`, 1), "needs the number plan of SE")

	// Without its area code (#1133): a country whose codes are known, and a
	// main number that has one
	local := strings.Replace(reg, `"format":"national"`, `"format":"subscriber"`, 1)
	if tpl, err = Decode([]byte(local)); err != nil {
		t.Fatal(err)
	}
	if trunk, _, err = tpl.ToTrunk(accountInput()); err != nil || trunk.Username != "23125100" {
		t.Fatalf("username %q (%v), want 23125100", trunk.Username, err)
	}
	mobile := accountInput()
	mobile.Numbers = []string{"+4917139200001"}
	if _, _, err = tpl.ToTrunk(mobile); err == nil || !strings.Contains(err.Error(), "needs an area code") {
		t.Errorf("a mobile number as the main number: %v", err)
	}
	checkError(t, strings.Replace(local, `"country": "DE"`, `"country": "AT"`, 1), "needs the area codes of AT")
}

// A provider that names an IPv6 address (#1134) gets a template; the trunk
// it makes passes Asterisk's checks when SIP over IPv6 is on, and only then.
func TestAnIPv6HostConvertsForAsterisk(t *testing.T) {
	v6 := strings.Replace(testTemplate, `"host":"peer.example.net"`, `"host":"2001:db8:100:657::1"`, 1)
	tpl, err := Decode([]byte(v6))
	if err != nil {
		t.Fatalf("a template with an IPv6 peer: %v", err)
	}
	trunk, _, err := tpl.ToTrunk(accountInput())
	if err != nil {
		t.Fatal(err)
	}
	if trunk.Host != "2001:db8:100:657::1" || !trunk.IPv6() {
		t.Fatalf("host %q, IPv6 %v", trunk.Host, trunk.IPv6())
	}
	cfg := asteriskConfig(t)
	cfg.Trunks = []astconf.Trunk{trunk}
	if err := astconf.Validate(cfg); err == nil || !strings.Contains(err.Error(), "turn on SIP over IPv6") {
		t.Fatalf("Validate without IPv6 = %v", err)
	}
	cfg.System.IPv6Address = "::"
	if err := astconf.Validate(cfg); err != nil {
		t.Fatalf("Validate with IPv6: %v", err)
	}
	for _, bad := range []string{"[2001:db8::1]", "2001:db8::1%eth0", ":::", "fe80::1", "fd00::1"} {
		t.Run(bad, func(t *testing.T) {
			if _, err := Decode([]byte(strings.Replace(testTemplate, `"host":"peer.example.net"`, `"host":"`+bad+`"`, 1))); err == nil {
				t.Fatalf("Decode accepted %s", bad)
			}
		})
	}
}

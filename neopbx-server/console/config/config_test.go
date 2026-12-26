package config

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

// The VM image serves HTTPS itself on every address and keeps the plain
// port for its own tools (#839).
func TestPlainHostMovesOnlyThePlainListener(t *testing.T) {
	c, err := Load(env(map[string]string{"NEOPBX_HOST": "0.0.0.0", "NEOPBX_PLAIN_HOST": "127.0.0.1"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr() != "127.0.0.1:3376" {
		t.Errorf("the plain listener is on %s, want 127.0.0.1:3376", c.Addr())
	}
	if c.Host != "0.0.0.0" {
		t.Errorf("the other listeners are on %s, want 0.0.0.0", c.Host)
	}
	c, err = Load(env(map[string]string{"NEOPBX_HOST": "0.0.0.0"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr() != "0.0.0.0:3376" {
		t.Errorf("without NEOPBX_PLAIN_HOST the plain listener is on %s, want 0.0.0.0:3376", c.Addr())
	}
}

func TestDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"NEOPBX_DATA_DIR": "/srv/pbx"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "127.0.0.1" || c.Port != 3376 || c.Addr() != "127.0.0.1:3376" {
		t.Errorf("listener %s:%d", c.Host, c.Port)
	}
	if c.DatabasePath != "/srv/pbx/neopbx.db" || c.Database.DSN != "" || c.Database.Postgres {
		t.Errorf("database %+v, path %s", c.Database, c.DatabasePath)
	}
	if c.LogFormat != "text" || c.LogLevel != "info" || c.DefaultLanguage != "en" || c.TimeZone.String() != "UTC" {
		t.Errorf("log %s/%s, language %s, zone %s", c.LogFormat, c.LogLevel, c.DefaultLanguage, c.TimeZone)
	}
	if !c.Metrics || c.MetricsPublic || !c.MetricsHTTP || !c.TimeSync || len(c.NTPServers) != 3 || c.BodyLimitBytes != 1<<20 {
		t.Errorf("switches %+v", c)
	}
	if c.TrustProxy.Enabled() {
		t.Error("a proxy is trusted by default")
	}
}

func TestEnvironmentAndSavedValues(t *testing.T) {
	e := env(map[string]string{
		"NEOPBX_PORT":             "4000",
		"NEOPBX_HOST":             "0.0.0.0",
		"NEOPBX_DATABASE_URL":     "postgres://neopbx@db.example.com/neopbx",
		"NEOPBX_METRICS_PUBLIC":   "YES",
		"NEOPBX_DEFAULT_LANGUAGE": "fr",
		"NEOPBX_TIMEZONE":         "Europe/Paris",
		"NEOPBX_CORS_ORIGINS":     " https://a.example.com, ,https://b.example.com",
	})
	c, err := Load(e, map[string]string{"default_language": "de", "timezone": "Europe/Berlin", "port": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 4000 || c.Host != "0.0.0.0" || !c.Database.Postgres || !c.MetricsPublic {
		t.Errorf("environment not read: %+v", c)
	}
	if c.DefaultLanguage != "de" || c.TimeZone.String() != "Europe/Berlin" {
		t.Errorf("saved values do not win: language %s, zone %s", c.DefaultLanguage, c.TimeZone)
	}
	if len(c.CORSOrigins) != 2 || c.CORSOrigins[1] != "https://b.example.com" {
		t.Errorf("origins %q", c.CORSOrigins)
	}
}

func TestEveryWrongValueIsNamed(t *testing.T) {
	_, err := Load(env(map[string]string{
		"NEOPBX_PORT":        "70000",
		"NEOPBX_METRICS":     "maybe",
		"NEOPBX_LOG_FORMAT":  "xml",
		"NEOPBX_TIMEZONE":    "Mars/Base",
		"NEOPBX_TRUST_PROXY": "not an address",
	}), nil)
	if err == nil {
		t.Fatal("wrong values were taken")
	}
	for _, name := range []string{"NEOPBX_PORT", "NEOPBX_METRICS", "NEOPBX_LOG_FORMAT", "NEOPBX_TIMEZONE", "NEOPBX_TRUST_PROXY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}

func TestDefaultDataDir(t *testing.T) {
	home := func() (string, error) { return "/home/ada", nil }
	noHome := func() (string, error) { return "", errors.New("none") }
	for _, c := range []struct {
		euid int
		env  map[string]string
		home func() (string, error)
		want string
	}{
		{0, nil, home, "/var/lib/neopbx"},
		{1000, nil, home, "/home/ada/.local/share/neopbx"},
		{1000, map[string]string{"XDG_DATA_HOME": "/data/ada"}, home, "/data/ada/neopbx"},
		{1000, nil, noHome, "/var/lib/neopbx"},
	} {
		if got := defaultDataDir(c.euid, env(c.env), c.home); got != c.want {
			t.Errorf("euid %d %v: %s, want %s", c.euid, c.env, got, c.want)
		}
	}
}

// The table in the package comment names every setting of Settings and
// nothing else, with the same default.
func TestTheDocNamesEverySetting(t *testing.T) {
	doc, err := os.ReadFile("doc.go")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile(`(?m)^//\t(NEOPBX_[A-Z0-9_]+)\s+(\S+(?: \S+)*?)\s{2,}`)
	inDoc := map[string]string{}
	for _, m := range row.FindAllStringSubmatch(string(doc), -1) {
		inDoc[m[1]] = m[2]
	}
	for _, s := range Settings {
		def, ok := inDoc[s.Env]
		if !ok {
			t.Errorf("%s is not in the table of doc.go", s.Env)
			continue
		}
		if s.Default != "" && !strings.HasPrefix(s.Default, strings.TrimSuffix(def, "...")) {
			t.Errorf("%s: the table says %q, the code %q", s.Env, def, s.Default)
		}
		delete(inDoc, s.Env)
	}
	for name := range inDoc {
		t.Errorf("doc.go names %s, which Settings lacks", name)
	}
}

// Every NEOPBX_ variable the server's code reads is a setting of the
// table, so a new variable cannot go undocumented.
func TestEveryVariableInTheCodeIsASetting(t *testing.T) {
	known := map[string]bool{}
	for _, s := range Settings {
		known[s.Env] = true
	}
	// Variables of the test tools, not of the server
	for _, v := range []string{"NEOPBX_TEST_POSTGRES_DSN", "NEOPBX_LOGGING_FATAL_CHILD", "NEOPBX_ASTERISK_IMAGE", "NEOPBX_SANDBOX",
		"NEOPBX_CALLS_CORES", "NEOPBX_CALLS_CORE_ON_FAILURE", "NEOPBX_ASTERISK_LEVEL",
		"NEOPBX_SANDBOX_ROLE", "NEOPBX_SANDBOX_ROLE_ARGS", "NEOPBX_SANDBOX_BINARY", "NEOPBX_SANDBOX_RUN_FOLDERS"} {
		known[v] = true
	}
	// The test stack's only, refused on any other server (sipws.CheckMoveCalm, docs/test-stack.md): a
	// shorter hour of calm before moves off an old SIP keeper, so the update test fits in a run
	known["NEOPBX_TEST_KEEPER_MOVE_CALM"] = true
	// The same: the fake Discord the test stack's bots talk to (discord.TestAddress)
	known["NEOPBX_TEST_DISCORD_URL"] = true
	// The desktop fax printer program's, not the server's (docs/desktop-fax.md): ask Windows' prompt for the
	// administrator's step even with the rights (the Windows runner's tests)
	known["NEOPBX_FAX_PRINTER_ASK_WINDOWS"] = true
	// The command line's own variables (the server's address and token
	// for neopbx) are documented in its reference, and only package
	// pbxcli may read them. None of them may be a setting of the server.
	cli := map[string]bool{}
	for _, v := range pbxcli.Variables() {
		if known[v] {
			t.Errorf("%s is a setting of the server and a variable of the command line", v)
		}
		cli[v] = true
	}
	use := regexp.MustCompile(`"(NEOPBX_[A-Z0-9_]+)"`)
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		inCLI := filepath.Base(filepath.Dir(path)) == "pbxcli"
		for _, m := range use.FindAllStringSubmatch(string(text), -1) {
			if inCLI && cli[m[1]] {
				continue
			}
			if !known[m[1]] {
				t.Errorf("%s reads %s, which is not in config.Settings", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTemplateHasEverySettingButTheEnvFile(t *testing.T) {
	tpl := Template()
	if len(tpl) != len(Settings)-1 {
		t.Errorf("%d entries for %d settings", len(tpl), len(Settings))
	}
	for _, e := range tpl {
		if e.Key == "NEOPBX_ENV_FILE" || len(e.About) == 0 {
			t.Errorf("entry %+v", e)
		}
	}
}

func TestLoadSecretMakesTheFileOnce(t *testing.T) {
	dir := t.TempDir()
	c := &Config{DataDir: dir}
	first, err := c.LoadSecret()
	if err != nil || len(first) != 64 {
		t.Fatalf("secret %q, %v", first, err)
	}
	info, err := os.Stat(filepath.Join(dir, SecretFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file %v, %v", info, err)
	}
	if again, _ := c.LoadSecret(); again != first {
		t.Error("a second start made a new secret")
	}
	c.Secret = "from-the-environment"
	if got, _ := c.LoadSecret(); got != "from-the-environment" {
		t.Errorf("NEOPBX_SECRET not used: %q", got)
	}
}

// The Asterisk settings: defaults, saved values over the environment, and
// every value that does not read is named.
// The default RTP range leaves out 10080, which browsers never send to
// (#1201). The old default, saved or in the environment as installers wrote
// it, moves to the new one by itself; any other range stays as it was.
func TestTheRTPRangeLeavesOutThePortBrowsersBlock(t *testing.T) {
	c, err := Load(env(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if RTPRangeHoldsBlockedPort(c.RTPPortStart, c.RTPPortEnd) || c.RTPPortStart != 10082 || c.RTPPortEnd != 10999 {
		t.Errorf("default range %d-%d", c.RTPPortStart, c.RTPPortEnd)
	}
	for name, src := range map[string]struct {
		env   map[string]string
		saved map[string]string
	}{
		"environment": {env: map[string]string{"NEOPBX_RTP_PORT_START": "10000", "NEOPBX_RTP_PORT_END": "10999"}},
		"saved":       {saved: map[string]string{"rtp.port_start": "10000", "rtp.port_end": "10999"}},
	} {
		c, err := Load(env(src.env), src.saved)
		if err != nil {
			t.Fatal(err)
		}
		if c.RTPPortStart != 10082 || c.RTPPortEnd != 10999 {
			t.Errorf("old default from the %s: %d-%d, want 10082-10999", name, c.RTPPortStart, c.RTPPortEnd)
		}
	}
	c, err = Load(env(map[string]string{"NEOPBX_RTP_PORT_START": "10000", "NEOPBX_RTP_PORT_END": "20000"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.RTPPortStart != 10000 || c.RTPPortEnd != 20000 || !RTPRangeHoldsBlockedPort(c.RTPPortStart, c.RTPPortEnd) {
		t.Errorf("a range set by hand changed: %d-%d", c.RTPPortStart, c.RTPPortEnd)
	}
	for _, r := range []struct {
		start, end int
		holds      bool
	}{{10000, 10080, true}, {10080, 10090, true}, {10000, 10079, false}, {10081, 10999, false}, {20000, 30000, false}} {
		if got := RTPRangeHoldsBlockedPort(r.start, r.end); got != r.holds {
			t.Errorf("%d-%d holds 10080: %v, want %v", r.start, r.end, got, r.holds)
		}
	}
}

func TestAsteriskSettings(t *testing.T) {
	c, err := Load(env(map[string]string{"NEOPBX_DATA_DIR": "/srv/pbx"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Asterisk || c.AsteriskConfigDir != "/etc/asterisk" || c.AsteriskSpoolDir != "/var/spool/asterisk" || c.AsteriskControl != "/run/asterisk/asterisk.ctl" {
		t.Errorf("paths %+v", c)
	}
	if c.AsteriskARIURL != "http://127.0.0.1:8088" || c.ARIHost != "127.0.0.1" || c.ARIPort != 8088 {
		t.Errorf("ARI %s %s %d", c.AsteriskARIURL, c.ARIHost, c.ARIPort)
	}
	if c.SIPPort != 5060 || c.SIPTLSPort != 5061 || c.RTPPortStart != 10082 || c.RTPPortEnd != 10999 || c.ExternalAddress != "" || c.LocalNetworks != nil || !c.MetricsAsterisk {
		t.Errorf("ports and NAT %+v", c)
	}

	c, err = Load(env(map[string]string{
		"NEOPBX_ASTERISK":         "off",
		"NEOPBX_ASTERISK_ARI_URL": "http://[::1]:8089/",
		"NEOPBX_SIP_PORT":         "5070",
		"NEOPBX_EXTERNAL_ADDRESS": "203.0.113.7",
		"NEOPBX_LOCAL_NETWORKS":   "10.0.0.0/8",
	}), map[string]string{"sip.port": "5080", "nat.local_networks": "192.168.1.7/24, fd00::/8", "rtp.port_end": "12000"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Asterisk || c.AsteriskARIURL != "http://[::1]:8089" || c.ARIHost != "::1" || c.ARIPort != 8089 {
		t.Errorf("switch and ARI: %v %s", c.Asterisk, c.AsteriskARIURL)
	}
	if c.SIPPort != 5080 || c.RTPPortEnd != 12000 || c.ExternalAddress != "203.0.113.7" || strings.Join(c.LocalNetworks, ",") != "192.168.1.0/24,fd00::/8" {
		t.Errorf("saved values do not win: %d %d %v", c.SIPPort, c.RTPPortEnd, c.LocalNetworks)
	}

	for name, value := range map[string]string{
		"NEOPBX_ASTERISK_ARI_URL":    "http://localhost:8088",
		"NEOPBX_ASTERISK_CONFIG_DIR": "etc/asterisk",
		"NEOPBX_LOCAL_NETWORKS":      "10.0.0.0/8, office",
		"NEOPBX_RTP_PORT_START":      "11000",
		"NEOPBX_SIP_TLS_PORT":        "5060",
	} {
		_, err := Load(env(map[string]string{name: value}), nil)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: %v", name, value, err)
		}
	}
	for _, u := range []string{"https://127.0.0.1:8088", "http://u:p@127.0.0.1:8088", "http://127.0.0.1:8088/ari", "http://127.0.0.1",
		"http://0.0.0.0:8088", "http://192.0.2.1:8088", "http://[2001:db8::1]:8088"} {
		if _, err := Load(env(map[string]string{"NEOPBX_ASTERISK_ARI_URL": u}), nil); err == nil {
			t.Errorf("ARI URL %s was taken", u)
		}
	}
}

// The console address (NEOPBX_PUBLIC_URL) and the certificate's host name
// (NEOPBX_PUBLIC_HOST) are one address: each fills in the other, and both
// set must agree while the server serves HTTPS itself.
func TestConsoleAddressAndPublicHostAreOneAddress(t *testing.T) {
	load := func(env, saved map[string]string) (*Config, error) {
		return Load(func(k string) string { return env[k] }, saved)
	}
	for _, c := range []struct {
		name       string
		env, saved map[string]string
		url, host  string
		derived    bool
		refused    bool
	}{
		{name: "the host with HTTPS gives the address", env: map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_HOST": "pbx.example.com"},
			url: "https://pbx.example.com", host: "pbx.example.com", derived: true},
		{name: "on another HTTPS port", env: map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_HTTPS_PORT": "8443", "NEOPBX_PUBLIC_HOST": "pbx.example.com"},
			url: "https://pbx.example.com:8443", host: "pbx.example.com", derived: true},
		{name: "without HTTPS the host gives no address", env: map[string]string{"NEOPBX_PUBLIC_HOST": "pbx.example.com"},
			host: "pbx.example.com"},
		{name: "the address gives the host", env: map[string]string{"NEOPBX_PUBLIC_URL": "https://pbx.example.com"},
			url: "https://pbx.example.com", host: "pbx.example.com"},
		{name: "an IP address gives no host name", env: map[string]string{"NEOPBX_PUBLIC_URL": "http://192.0.2.10:3376"},
			url: "http://192.0.2.10:3376"},
		{name: "two hosts with HTTPS on", env: map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_URL": "https://a.example.com", "NEOPBX_PUBLIC_HOST": "b.example.com"},
			refused: true},
		{name: "a saved host against the address", env: map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_URL": "https://a.example.com"},
			saved: map[string]string{"server.public_host": "b.example.com"}, refused: true},
		{name: "behind a proxy they may differ", env: map[string]string{"NEOPBX_PUBLIC_URL": "https://a.example.com", "NEOPBX_PUBLIC_HOST": "sip.example.com"},
			url: "https://a.example.com", host: "sip.example.com"},
		{name: "the same host twice", env: map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_URL": "https://pbx.example.com", "NEOPBX_PUBLIC_HOST": "PBX.example.com"},
			url: "https://pbx.example.com", host: "pbx.example.com"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := load(c.env, c.saved)
			if c.refused {
				if !errors.Is(err, ErrConsoleAddress) {
					t.Fatalf("not refused: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.PublicURL != c.url || cfg.PublicHost != c.host || cfg.PublicURLDerived != c.derived {
				t.Errorf("url %q host %q derived %v", cfg.PublicURL, cfg.PublicHost, cfg.PublicURLDerived)
			}
		})
	}
	cfg, err := load(map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_URL": "https://a.example.com"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CheckConsoleAddress(map[string]string{"server.public_host": "b.example.com"}) != ErrConsoleAddress ||
		cfg.CheckConsoleAddress(map[string]string{"server.public_host": "a.example.com"}) != nil {
		t.Error("CheckConsoleAddress")
	}
}

// A call takes two legs, each with an even RTP port and the odd RTCP port
// above it, so a range carries a quarter of its ports in calls (P96).
func TestTheRTPRangeCarriesAQuarterOfItsPortsInCalls(t *testing.T) {
	for _, c := range []struct{ start, end, calls int }{
		{10082, 10999, 229}, {10082, 10085, 1}, {10082, 10084, 0}, {10083, 10090, 1}, {10000, 10001, 0}, {10000, 10003, 1}, {20000, 19000, 0},
	} {
		if got := RTPCallsCarried(c.start, c.end); got != c.calls {
			t.Errorf("%d-%d carries %d calls, want %d", c.start, c.end, got, c.calls)
		}
	}
}

// A native install runs LiveKit without SIP and Egress, so its server
// refuses dial-in and recordings even when started by hand (#506).
func TestANativeServerRefusesDialInAndRecordings(t *testing.T) {
	for _, key := range []string{"NEOPBX_MEETINGS_DIAL_IN", "NEOPBX_MEETINGS_RECORDING"} {
		set := map[string]string{"NEOPBX_MEETINGS": "on", key: "on", "NEOPBX_INSTALL_KIND": "native"}
		if _, err := Load(env(set), nil); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("native with %s: %v", key, err)
		}
		set["NEOPBX_INSTALL_KIND"] = "docker"
		if _, err := Load(env(set), nil); err != nil {
			t.Errorf("docker with %s: %v", key, err)
		}
	}
}

// The bus is a loopback address with a port or a socket path, and LiveKit
// SIP's RTP ports stay above 1023 and apart from Asterisk's (#2257).
func TestTheMeetingsBusAndLiveKitSIPsPortsAreChecked(t *testing.T) {
	base := func() map[string]string {
		return map[string]string{"NEOPBX_MEETINGS": "on", "NEOPBX_MEETINGS_DIAL_IN": "on"}
	}
	for bus, ok := range map[string]bool{"127.0.0.1:6390": true, "/run/neopbx-bus/valkey.sock": true, "127.0.0.1:x": false,
		"127.0.0.1:0": false, "10.0.0.1:6390": false, "run/valkey.sock": false, "/run/../etc/x": false, "/run/a b": false} {
		set := base()
		set["NEOPBX_MEETINGS_BUS_ADDRESS"] = bus
		_, err := Load(env(set), nil)
		if got := err == nil; got != ok {
			t.Errorf("bus %q: %v", bus, err)
		}
	}
	set := base()
	set["NEOPBX_MEETINGS_RTC_PORT_START"], set["NEOPBX_MEETINGS_RTC_PORT_END"] = "1100", "65400"
	if _, err := Load(env(set), nil); err == nil || !strings.Contains(err.Error(), "below 1024") {
		t.Errorf("LiveKit SIP's ports below 1024: %v", err)
	}
	set = base()
	set["NEOPBX_RTP_PORT_START"], set["NEOPBX_RTP_PORT_END"] = "51100", "51300"
	if _, err := Load(env(set), nil); err == nil || !strings.Contains(err.Error(), "LiveKit SIP's RTP ports 51000-51199 overlap Asterisk's") {
		t.Errorf("LiveKit SIP's ports on Asterisk's: %v", err)
	}
}

func TestAMeetingsFolderInTheDataFolderIsTheOneNamed(t *testing.T) {
	for value, want := range map[string]string{"": "/srv/pbx/meetings/recordings", "DATA_DIR/meetings/recordings": "/srv/pbx/meetings/recordings",
		"DATA_DIR/rec": "/srv/pbx/rec", "/mnt/rec": "/mnt/rec"} {
		c, err := Load(env(map[string]string{"NEOPBX_DATA_DIR": "/srv/pbx", "NEOPBX_MEETINGS_RECORDINGS_DIR": value}), nil)
		if err != nil || c.Meetings.RecordingsDir != want {
			t.Errorf("%q: %q %v, want %q", value, c.Meetings.RecordingsDir, err, want)
		}
	}
}

// With LiveKit SIP and Valkey as units, which neopbx.sh says in the
// server's unit, a native server takes dial-in; recordings stay refused
// (#2257).
func TestANativeServerTakesDialInWithItsUnits(t *testing.T) {
	set := map[string]string{"NEOPBX_MEETINGS": "on", "NEOPBX_MEETINGS_DIAL_IN": "on", "NEOPBX_INSTALL_KIND": "native", "NEOPBX_MEETINGS_NATIVE_DIAL_IN": "on"}
	if _, err := Load(env(set), nil); err != nil {
		t.Errorf("native with its dial-in units: %v", err)
	}
	set["NEOPBX_MEETINGS_RECORDING"] = "on"
	if _, err := Load(env(set), nil); err == nil || !strings.Contains(err.Error(), "NEOPBX_MEETINGS_RECORDING") {
		t.Errorf("native recordings with the dial-in units: %v", err)
	}
	delete(set, "NEOPBX_MEETINGS_RECORDING")
	set["NEOPBX_MEETINGS_NATIVE_DIAL_IN"] = "off"
	if _, err := Load(env(set), nil); err == nil || !strings.Contains(err.Error(), "NEOPBX_MEETINGS_DIAL_IN") {
		t.Errorf("native dial-in without its units: %v", err)
	}
}

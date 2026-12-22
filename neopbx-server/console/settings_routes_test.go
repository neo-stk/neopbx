package console

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

var settingsRoutes = []struct {
	method, path string
	body         any
}{
	{"GET", "/api/settings/general", nil},
	{"PATCH", "/api/settings/general", map[string]any{"server_name": "x"}},
	{"GET", "/api/settings/network", nil},
	{"PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 11999}},
	{"GET", "/api/settings/appearance", nil},
	{"PATCH", "/api/settings/appearance", map[string]any{"app_name": "x"}},
	{"PUT", "/api/settings/appearance/files/logo", map[string]any{"content_type": "image/png", "data_base64": ""}},
	{"DELETE", "/api/settings/appearance/files/logo", nil},
	{"POST", "/api/settings/appearance/themes", map[string]any{"name": "x"}},
	{"PATCH", "/api/settings/appearance/themes/1", map[string]any{"name": "x"}},
	{"DELETE", "/api/settings/appearance/themes/1", nil},
}

// Only an account with server.config reaches the settings.
func TestSettingsRoutesNeedServerConfig(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		s.addUser(owner, "ursula", defaultDepartment(t, owner), "user")
		user := s.login("ursula", "ursula-password", "192.0.2.21")
		anon := s.client("192.0.2.22")
		for _, c := range settingsRoutes {
			if a := anon.do(c.method, c.path, c.body); a.status != 401 {
				t.Errorf("%s %s without a sign-in: %d %s", c.method, c.path, a.status, a.raw)
			}
			if a := user.do(c.method, c.path, c.body); a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("%s %s as a user: %d %s", c.method, c.path, a.status, a.raw)
			}
		}
	})
}

// A browser session proves the password again before it changes a
// setting; an API token with server.config needs no step-up (decision
// P26). Reads need none.
func TestSettingsWritesNeedAStepUpFromASession(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "settings script", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.23")
		script.bearer = tok
		for _, c := range settingsRoutes {
			a := owner.do(c.method, c.path, c.body)
			if c.method == "GET" {
				if a.status != 200 {
					t.Errorf("%s %s: %d %s", c.method, c.path, a.status, a.raw)
				}
				continue
			}
			if a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s %s without a step-up: %d %s", c.method, c.path, a.status, a.raw)
			}
			if a := script.do(c.method, c.path, c.body); a.code() == "step_up_required" || a.code() == "permission_denied" || a.status == 401 {
				t.Errorf("%s %s with a token: %d %s", c.method, c.path, a.status, a.raw)
			}
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/general", map[string]any{"server_name": "After the step-up"}).want(t, 200, "after the step-up")
	})
}

func auditActions(t *testing.T, owner *client, action string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, e := range owner.do("GET", "/api/audit-log?action="+action, nil).want(t, 200, "audit").items() {
		out = append(out, e.(map[string]any))
	}
	return out
}

func TestGeneralSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		// The zone is the process's: each run starts from UTC and puts it back
		t.Cleanup(serverzone.Swap(time.UTC))
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		g := owner.do("GET", "/api/settings/general", nil).want(t, 200, "general").data()
		if g["server_name"] != "" || g["default_language"] != "en" || g["time_zone"] != "UTC" || g["default_formats"] != "" || g["default_clock"] != "" {
			t.Fatalf("defaults %v", g)
		}
		for _, bad := range []map[string]any{
			{"server_name": strings.Repeat("x", 61)}, {"server_name": "a\nb"}, {"default_language": "xx"}, {"time_zone": "Mars/Base"},
			{"time_zone": ""}, {"default_formats": "xx-XX"}, {"default_clock": "25h"}, {"unknown": 1},
		} {
			if a := owner.do("PATCH", "/api/settings/general", bad); a.status != 400 {
				t.Errorf("%v: %d %s", bad, a.status, a.raw)
			}
		}
		g = owner.do("PATCH", "/api/settings/general", map[string]any{
			"server_name": " Head office ", "default_language": "de", "time_zone": "Europe/Berlin", "default_formats": "de-DE", "default_clock": "24h",
		}).want(t, 200, "save").data()
		if g["server_name"] != "Head office" || g["default_language"] != "de" || g["time_zone"] != "Europe/Berlin" || g["default_formats"] != "de-DE" {
			t.Errorf("saved %v", g)
		}
		// The default language applies at once to a request that names none
		anon := s.client("192.0.2.30")
		boot := string(anon.do("GET", "/console-boot.js", nil).raw)
		if !strings.Contains(boot, `"lang":"de"`) || !strings.Contains(boot, `"server_name":"Head office"`) {
			t.Errorf("boot object %s", boot[strings.LastIndex(boot, "({"):])
		}
		b := owner.do("GET", "/api/console/bootstrap", nil).data()
		if b["server_time_zone"] != "Europe/Berlin" || b["default_formats"] != "de-DE" || b["default_clock"] != "24h" || b["server_name"] != "Head office" {
			t.Errorf("bootstrap %v %v %v", b["server_time_zone"], b["default_formats"], b["default_clock"])
		}
		entries := auditActions(t, owner, "settings.general_changed")
		if len(entries) != 1 {
			t.Fatalf("audit %v", entries)
		}
		// Saving the same again changes nothing and writes no entry
		owner.do("PATCH", "/api/settings/general", map[string]any{"server_name": "Head office"}).want(t, 200, "same")
		if n := len(auditActions(t, owner, "settings.general_changed")); n != 1 {
			t.Errorf("%d entries after a save without a change", n)
		}
		// Only what changed is saved: the clock row exists, an untouched setting has none
		if _, ok, _ := db.GetConfig(context.Background(), "formats.clock"); !ok {
			t.Error("the clock was not saved")
		}
		owner.do("PATCH", "/api/settings/general", map[string]any{"default_clock": ""}).want(t, 200, "clear")
		if _, ok, _ := db.GetConfig(context.Background(), "formats.clock"); ok {
			t.Error("an empty clock kept its row")
		}
	})
}

func TestNetworkSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_PORT": "3376"})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		n := owner.do("GET", "/api/settings/network", nil).want(t, 200, "network").data()
		if n["sip_port"] != 5060.0 || n["rtp_port_start"] != 10082.0 || n["rtp_port_end"] != 10999.0 || n["sip_ipv6"] != "off" || n["external_address"] != "" || len(n["local_networks"].([]any)) != 0 || len(toStrings(n["automatic_local_networks"])) != 0 {
			t.Fatalf("defaults %v", n)
		}
		for _, tc := range []struct {
			body map[string]any
			code string
		}{
			{map[string]any{"sip_port": 0}, "sip_port_invalid"},
			// Asterisk cannot listen below 1024 (#218)
			{map[string]any{"sip_port": 506}, "sip_port_invalid"},
			{map[string]any{"sip_tls_port": 1023}, "sip_tls_port_invalid"},
			{map[string]any{"sip_tls_port": 70000}, "sip_tls_port_invalid"},
			{map[string]any{"sip_tls_port": 5060}, "ports_same"},
			{map[string]any{"rtp_port_start": 20000}, "rtp_range_invalid"},
			{map[string]any{"rtp_port_start": 80}, "rtp_range_invalid"},
			{map[string]any{"rtp_port_start": 10000}, "rtp_range_holds_blocked_port"},
			{map[string]any{"rtp_port_start": 10080, "rtp_port_end": 10500}, "rtp_range_holds_blocked_port"},
			{map[string]any{"rtp_port_start": 9000, "rtp_port_end": 10080}, "rtp_range_holds_blocked_port"},
			{map[string]any{"sip_port": 3376}, "port_taken"},
			{map[string]any{"sip_port": 8088}, "port_taken"},
			{map[string]any{"sip_port": 10500}, "port_in_rtp_range"},
			{map[string]any{"rtp_port_start": 5000, "rtp_port_end": 6000}, "port_in_rtp_range"},
			{map[string]any{"sip_ipv6": "maybe"}, "sip_ipv6_invalid"},
			{map[string]any{"external_address": "pbx..example"}, "external_address_invalid"},
			{map[string]any{"external_address": "-a.example"}, "external_address_invalid"},
			{map[string]any{"external_address": "2001:db8::9"}, "external_address_requires_ipv4"},
			{map[string]any{"local_networks": []string{"192.168.1.0/24", "office"}}, "local_network_invalid"},
		} {
			if a := owner.do("PATCH", "/api/settings/network", tc.body); a.status != 400 || a.code() != tc.code {
				t.Errorf("%v: %d %s, want %s", tc.body, a.status, a.raw, tc.code)
			}
		}
		a := owner.do("PATCH", "/api/settings/network", map[string]any{
			"sip_port": 5070, "rtp_port_start": 12000, "rtp_port_end": 12999, "external_address": "203.0.113.10", "sip_ipv6": "on",
			"local_networks": []string{" 192.168.10.0/24", "10.0.0.0/8", "192.168.10.0/24"},
		}).want(t, 200, "save").data()
		set := a["settings"].(map[string]any)
		if set["sip_port"] != 5070.0 || set["rtp_port_end"] != 12999.0 || set["external_address"] != "203.0.113.10" || set["sip_ipv6"] != "on" ||
			strings.Join(toStrings(set["local_networks"]), ",") != "192.168.10.0/24,10.0.0.0/8" {
			t.Errorf("saved %v", set)
		}
		if a["apply"] != nil {
			t.Errorf("apply without Asterisk: %v", a["apply"])
		}
		if got := strings.Join(toStrings(set["automatic_local_networks"]), ","); !strings.Contains(got, "127.0.0.1/32") {
			t.Errorf("automatic local networks after save: %s", got)
		}

		ctx := context.Background()
		for k, want := range map[string]string{"sip.port": "5070", "rtp.port_start": "12000", "sip.ipv6": "on", "nat.external_address": "203.0.113.10", "nat.local_networks": "192.168.10.0/24,10.0.0.0/8"} {
			if v, _, _ := db.GetConfig(ctx, k); v != want {
				t.Errorf("%s = %q, want %q", k, v, want)
			}
		}
		if _, ok, _ := db.GetConfig(ctx, "sip.tls_port"); ok {
			t.Error("an unchanged port was saved")
		}
		if got := owner.do("GET", "/api/settings/network", nil).data(); got["sip_port"] != 5070.0 || !reflect.DeepEqual(got["automatic_local_networks"], set["automatic_local_networks"]) {
			t.Errorf("read back %v", got)
		}
		if e := auditActions(t, owner, "settings.network_changed"); len(e) != 1 {
			t.Errorf("audit %v", e)
		}
	})
}

// A range saved before 10080 was refused stays until it is changed: other
// network settings still save, and a new range that holds 10080 does not
// (#1201).
func TestNetworkSettingsKeepARangeThatHoldsTheBlockedPort(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	for k, v := range map[string]string{"rtp.port_start": "10000", "rtp.port_end": "12000"} {
		if err := db.SetConfig(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	owner := newServer(t, db, nil).setup()
	owner.stepUp(ownerPassword)
	n := owner.do("GET", "/api/settings/network", nil).want(t, 200, "network").data()
	if n["rtp_port_start"] != 10000.0 || n["rtp_port_end"] != 12000.0 {
		t.Fatalf("kept range %v-%v", n["rtp_port_start"], n["rtp_port_end"])
	}
	owner.do("PATCH", "/api/settings/network", map[string]any{"sip_port": 5070}).want(t, 200, "another setting")
	if a := owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 11000}); a.status != 400 || a.code() != "rtp_range_holds_blocked_port" {
		t.Errorf("a changed range that holds 10080: %d %s", a.status, a.raw)
	}
	owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_start": 10082}).want(t, 200, "the range above 10080")
}

// A new RTP range stays apart from the meetings' media ports and, with
// dial-in, LiveKit SIP's RTP ports, which the server would refuse at its
// next start (#2257).
func TestNetworkSettingsKeepTheRTPRangeApartFromTheMeetingsPorts(t *testing.T) {
	// The route reads the settings from the process's environment
	t.Setenv("NEOPBX_MEETINGS", "on")
	t.Setenv("NEOPBX_MEETINGS_DIAL_IN", "on")
	db := storetest.Migrated(t)
	owner := newServer(t, db, map[string]string{"NEOPBX_MEETINGS": "on", "NEOPBX_MEETINGS_DIAL_IN": "on"}).setup()
	owner.stepUp(ownerPassword)
	for _, rg := range [][2]int{{50500, 50600}, {51100, 51300}} {
		a := owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_start": rg[0], "rtp_port_end": rg[1]})
		if a.status != 400 || a.code() != "rtp_range_meetings_overlap" {
			t.Errorf("%d-%d: %d %s", rg[0], rg[1], a.status, a.raw)
		}
	}
	owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_start": 20000, "rtp_port_end": 20999}).want(t, 200, "a range apart from them")
}

// The old default saved as such loads as 10082 to 10999. Changing only the
// range's end must not bring the saved start of 10000 back, which would make
// a range that holds 10080 without the refusal seeing it (#1201).
func TestNetworkSettingsChangingTheEndOfTheOldDefaultKeepsTheNewStart(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	for k, v := range map[string]string{"rtp.port_start": "10000", "rtp.port_end": "10999"} {
		if err := db.SetConfig(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	owner := newServer(t, db, nil).setup()
	owner.stepUp(ownerPassword)
	n := owner.do("GET", "/api/settings/network", nil).want(t, 200, "network").data()
	if n["rtp_port_start"] != 10082.0 || n["rtp_port_end"] != 10999.0 {
		t.Fatalf("old default loads as %v-%v", n["rtp_port_start"], n["rtp_port_end"])
	}
	owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 11999}).want(t, 200, "a longer range")
	n = owner.do("GET", "/api/settings/network", nil).want(t, 200, "network after").data()
	if n["rtp_port_start"] != 10082.0 || n["rtp_port_end"] != 11999.0 {
		t.Errorf("after changing the end: %v-%v, want 10082-11999", n["rtp_port_start"], n["rtp_port_end"])
	}
}

func TestNetworkSettingsRequireIPv4BindForNAT(t *testing.T) {
	t.Setenv("NEOPBX_SIP_BIND", "2001:db8::8")
	owner := newServer(t, storetest.Migrated(t), nil).setup()
	owner.stepUp(ownerPassword)
	a := owner.do("PATCH", "/api/settings/network", map[string]any{"external_address": "203.0.113.10"})
	if a.status != 400 || a.code() != "external_address_requires_ipv4" {
		t.Fatalf("IPv6 bind with NAT: %d %s", a.status, a.raw)
	}
	owner.do("PATCH", "/api/settings/network", map[string]any{"local_networks": []string{"fd00::/8"}}).want(t, 200, "IPv6 without NAT")
}

// A server bound to one address has no transports on IPv6 besides it, so
// turning them on is refused with the reason (#154).
func TestNetworkSettingsRefuseIPv6OnOneAddress(t *testing.T) {
	t.Setenv("NEOPBX_SIP_BIND", "192.0.2.8")
	owner := newServer(t, storetest.Migrated(t), nil).setup()
	owner.stepUp(ownerPassword)
	if a := owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "on"}); a.status != 400 || a.code() != "sip_ipv6_one_address" {
		t.Fatalf("IPv6 with one address: %d %s", a.status, a.raw)
	}
	owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "off"}).want(t, 200, "off stays off")
}

// Turning IPv6 off is refused while a line or bridge in use has an IPv6
// address, and names them all; one that is off, or on IPv4, does not count
// (#2667).
func TestNetworkSettingsNameTheLinesIPv6OffTakesDown(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		owner := newServer(t, db, nil).setup()
		owner.stepUp(ownerPassword)
		line := func(name, host string, on bool) string {
			return owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp", "enabled": on,
				"settings": map[string]any{"mode": "address", "host": host}}).want(t, 201, name).data()["id"].(string)
		}
		six := line("Six", "2001:db8::20", true)
		line("Four", "192.0.2.20", true)
		line("Resting", "2001:db8::21", false)
		bridge := owner.do("POST", "/api/bridges", map[string]any{"name": "Branch", "mode": "address", "prefix": "8", "host": "2001:db8::30",
			"transport": "udp"}).want(t, 201, "bridge").data()["id"].(string)
		// They are out already while IPv6 is off, so other changes go through
		owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "off", "sip_port": 5070}).want(t, 200, "off stays off")
		owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "on"}).want(t, 200, "on")
		a := owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "off"})
		if a.status != 409 || a.code() != "sip_ipv6_lines" || !strings.Contains(string(a.raw), "down: Six, Branch.") {
			t.Fatalf("off with lines over IPv6: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/trunks/"+six, map[string]any{"enabled": false}).want(t, 200, "line off")
		owner.do("DELETE", "/api/bridges/"+bridge, nil).want(t, 200, "bridge gone")
		owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "off"}).want(t, 200, "off without lines over IPv6")
	})
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func pngBase64(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestAppearanceSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		ap := owner.do("GET", "/api/settings/appearance", nil).want(t, 200, "appearance").data()
		if ap["app_name"] != "" || ap["theme_mode"] != "system" || ap["theme_id"] != nil || len(ap["themes"].([]any)) != 0 {
			t.Fatalf("defaults %v", ap)
		}
		rev := ap["revision"].(string)
		css := owner.do("GET", "/css/branding.css", nil)
		etag := css.header.Get("ETag")
		if css.status != 200 || !strings.HasPrefix(css.header.Get("Content-Type"), "text/css") || etag != `"`+rev+`"` ||
			!strings.Contains(string(css.raw), ":root[data-theme='dark'] {\n\t--accent-blue: #58a6ff;") {
			t.Fatalf("branding.css %d %v\n%s", css.status, css.header, css.raw)
		}
		owner.headers["If-None-Match"] = etag
		if a := owner.do("GET", "/css/branding.css", nil); a.status != 304 {
			t.Errorf("the same revision: %d", a.status)
		}
		delete(owner.headers, "If-None-Match")

		// Texts, the default theme and an accent that reads
		ap = owner.do("PATCH", "/api/settings/appearance", map[string]any{
			"app_name": "Fernhill Phone", "footer_text": "Fernhill IT", "theme_mode": "dark", "accent_light": "#0B5C2E",
		}).want(t, 200, "save").data()
		if ap["app_name"] != "Fernhill Phone" || ap["theme_mode"] != "dark" || ap["accent_light"] != "#0b5c2e" || ap["revision"] == rev {
			t.Errorf("saved %v", ap)
		}
		if a := owner.do("GET", "/css/branding.css", nil); !strings.Contains(string(a.raw), "--accent-blue: #0b5c2e;") {
			t.Errorf("the accent is not in branding.css:\n%s", a.raw)
		}
		boot := string(s.client("192.0.2.40").do("GET", "/console-boot.js", nil).raw)
		if !strings.Contains(boot, `"app_name":"Fernhill Phone"`) || !strings.Contains(boot, `"theme_mode":"dark"`) {
			t.Errorf("boot %s", boot[strings.LastIndex(boot, "({"):])
		}
		b := owner.do("GET", "/api/console/bootstrap", nil).data()
		br := b["branding"].(map[string]any)
		if br["app_name"] != "Fernhill Phone" || br["footer_text"] != "Fernhill IT" || br["theme_mode"] != "dark" || br["revision"] != ap["revision"] {
			t.Errorf("bootstrap branding %v", br)
		}
		if b["palettes"].(map[string]any)["light"].(map[string]any)["accentBlue"] != "#0b5c2e" {
			t.Errorf("bootstrap palettes %v", b["palettes"])
		}

		// Refused: a pale accent, a broken colour, a long name, a wrong mode
		for _, tc := range []struct {
			body   map[string]any
			status int
			code   string
		}{
			{map[string]any{"accent_dark": "#1b2a4a"}, 422, "contrast_too_low"},
			{map[string]any{"accent_light": "#9ec5ff"}, 422, "contrast_too_low"},
			{map[string]any{"accent_light": "red"}, 400, "color_invalid"},
			{map[string]any{"app_name": strings.Repeat("n", 51)}, 400, "text_invalid"},
			{map[string]any{"theme_mode": "sepia"}, 400, "theme_mode_invalid"},
			{map[string]any{"theme_id": "999"}, 404, "theme_not_found"},
		} {
			a := owner.do("PATCH", "/api/settings/appearance", tc.body)
			if a.status != tc.status || a.code() != tc.code {
				t.Errorf("%v: %d %s", tc.body, a.status, a.raw)
			}
		}
		a := owner.do("PATCH", "/api/settings/appearance", map[string]any{"accent_dark": "#1b2a4a"})
		if msg, _ := a.body["error"].(string); !strings.Contains(msg, "Dark") || !strings.Contains(msg, "Page background") || !strings.Contains(msg, "4.5") {
			t.Errorf("the refusal does not say which pair: %q", msg)
		}
		if e := auditActions(t, owner, "settings.appearance_changed"); len(e) != 1 {
			t.Errorf("audit %d entries", len(e))
		}
	})
}

func TestAppearancePictures(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		anon := s.client("192.0.2.50")
		if a := anon.do("GET", "/branding/logo", nil); a.status != 404 {
			t.Errorf("no logo yet: %d", a.status)
		}
		fav := anon.do("GET", "/branding/favicon.svg", nil)
		if fav.status != 200 || fav.header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(string(fav.raw), "<svg") {
			t.Errorf("the NeoPBX favicon: %d %v", fav.status, fav.header)
		}
		data := pngBase64(t, 64, 32)
		p := owner.do("PUT", "/api/settings/appearance/files/logo", map[string]any{"content_type": "image/png", "data_base64": data}).want(t, 200, "upload").data()
		url := p["url"].(string)
		if p["kind"] != "logo" || p["content_type"] != "image/png" || !strings.HasPrefix(url, "/branding/logo?v=") {
			t.Errorf("picture %v", p)
		}
		got := anon.do("GET", url, nil)
		raw, _ := base64.StdEncoding.DecodeString(data)
		if got.status != 200 || got.header.Get("Content-Type") != "image/png" || !bytes.Equal(got.raw, raw) ||
			!strings.Contains(got.header.Get("Cache-Control"), "immutable") || !strings.Contains(got.header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("served %d %v", got.status, got.header)
		}
		if a := anon.do("GET", "/branding/logo?v=0000000000000", nil); strings.Contains(a.header.Get("Cache-Control"), "immutable") {
			t.Error("a wrong version is kept for a year")
		}
		if boot := string(anon.do("GET", "/console-boot.js", nil).raw); !strings.Contains(boot, `"logo_url":"`+url+`"`) {
			t.Errorf("boot has no logo url")
		}
		svgFav := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="8" fill="#0b5c2e"/></svg>`
		owner.do("PUT", "/api/settings/appearance/files/favicon", map[string]any{
			"content_type": "image/svg+xml", "data_base64": base64.StdEncoding.EncodeToString([]byte(svgFav)),
		}).want(t, 200, "favicon")
		if a := anon.do("GET", "/branding/favicon.svg", nil); string(a.raw) != svgFav {
			t.Errorf("uploaded favicon %s", a.raw)
		}
		for _, tc := range []struct {
			kind, ctype, data string
			status            int
			code              string
		}{
			{"logo", "image/svg+xml", base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)), 400, "picture_svg_parts"},
			{"favicon", "image/jpeg", data, 400, "picture_type"},
			{"logo", "image/jpeg", data, 400, "picture_mismatch"},
			{"logo", "image/png", "not base64!", 400, "picture_base64"},
			{"banner", "image/png", data, 404, "picture_kind_unknown"},
		} {
			a := owner.do("PUT", "/api/settings/appearance/files/"+tc.kind, map[string]any{"content_type": tc.ctype, "data_base64": tc.data})
			if a.status != tc.status || a.code() != tc.code {
				t.Errorf("%s %s: %d %s", tc.kind, tc.ctype, a.status, a.raw)
			}
		}
		a := owner.do("PUT", "/api/settings/appearance/files/logo", map[string]any{"content_type": "image/svg+xml",
			"data_base64": base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><g onload="x()"/></svg>`))})
		if msg, _ := a.body["error"].(string); !strings.Contains(msg, "onload") {
			t.Errorf("the refusal does not name the part: %q", msg)
		}
		owner.do("DELETE", "/api/settings/appearance/files/logo", nil).want(t, 200, "remove")
		if a := anon.do("GET", "/branding/logo", nil); a.status != 404 {
			t.Errorf("after removal: %d", a.status)
		}
		if a := owner.do("DELETE", "/api/settings/appearance/files/logo", nil); a.status != 404 {
			t.Errorf("removed twice: %d", a.status)
		}
		if n := len(auditActions(t, owner, "settings.picture_uploaded")); n != 2 {
			t.Errorf("%d uploads in the audit log", n)
		}
		if n := len(auditActions(t, owner, "settings.picture_removed")); n != 1 {
			t.Errorf("%d removals in the audit log", n)
		}
	})
}

func TestAppearanceThemes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		builtin := owner.do("GET", "/api/settings/appearance", nil).data()["builtin"].(map[string]any)
		light, dark := builtin["light"].(map[string]any), builtin["dark"].(map[string]any)
		if len(light) != 13 {
			t.Fatalf("builtin %v", light)
		}
		dark2 := map[string]any{}
		for k, v := range dark {
			dark2[k] = v
		}
		dark2["bgPrimary"] = "#10161c"
		th := owner.do("POST", "/api/settings/appearance/themes", map[string]any{"name": "Fernhill", "light": light, "dark": dark2}).want(t, 201, "create").data()
		id := th["id"].(string)
		if th["name"] != "Fernhill" || th["dark"].(map[string]any)["bgPrimary"] != "#10161c" {
			t.Errorf("theme %v", th)
		}
		pale := map[string]any{}
		for k, v := range light {
			pale[k] = v
		}
		pale["textSecondary"] = "#b0b6b8"
		for _, tc := range []struct {
			body   map[string]any
			status int
			code   string
		}{
			{map[string]any{"name": "fernhill", "light": light, "dark": dark}, 409, "theme_name_taken"},
			{map[string]any{"name": "Pale", "light": pale, "dark": dark}, 422, "contrast_too_low"},
			{map[string]any{"name": "Half", "light": light}, 400, "theme_colors_missing"},
			{map[string]any{"name": "", "light": light, "dark": dark}, 400, "theme_name_invalid"},
			{map[string]any{"name": "Bad", "light": map[string]any{"bgPrimary": "white"}, "dark": dark}, 400, "color_invalid"},
			{map[string]any{"name": "Extra", "light": map[string]any{"accentBlueHover": "#000000"}, "dark": dark}, 400, "color_invalid"},
		} {
			if a := owner.do("POST", "/api/settings/appearance/themes", tc.body); a.status != tc.status || a.code() != tc.code {
				t.Errorf("%v: %d %s", tc.body["name"], a.status, a.raw)
			}
		}
		// In use: its colours are what branding.css says
		owner.do("PATCH", "/api/settings/appearance", map[string]any{"theme_id": id}).want(t, 200, "use")
		if css := owner.do("GET", "/css/branding.css", nil); !strings.Contains(string(css.raw), "--bg-primary: #10161c;") {
			t.Errorf("the theme is not in branding.css")
		}
		// A change of the theme in use shows at once, and is checked
		dark2["bgPrimary"] = "#0e1216"
		owner.do("PATCH", "/api/settings/appearance/themes/"+id, map[string]any{"dark": dark2}).want(t, 200, "change")
		if css := owner.do("GET", "/css/branding.css", nil); !strings.Contains(string(css.raw), "--bg-primary: #0e1216;") {
			t.Errorf("the change of the theme in use does not show")
		}
		if a := owner.do("PATCH", "/api/settings/appearance/themes/"+id, map[string]any{"light": pale}); a.status != 422 {
			t.Errorf("a pale change: %d %s", a.status, a.raw)
		}
		// The theme in use is checked with the console's accent laid over:
		// a surface its own light accent reads on, the accent in use does not
		owner.do("PATCH", "/api/settings/appearance", map[string]any{"accent_dark": "#58a6ff"}).want(t, 200, "accent")
		lifted := map[string]any{}
		for k, v := range dark2 {
			lifted[k] = v
		}
		lifted["bgElevated"], lifted["accentBlue"], lifted["borderPrimary"] = "#3a4040", "#9ecbff", "#8a9494"
		if a := owner.do("POST", "/api/settings/appearance/themes", map[string]any{"name": "Lifted", "light": light, "dark": lifted}); a.status != 201 {
			t.Fatalf("the lifted palette alone: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/settings/appearance/themes/"+id, map[string]any{"dark": lifted}); a.status != 422 || a.code() != "contrast_too_low" {
			t.Errorf("a change that breaks the accent in use: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/appearance", map[string]any{"accent_dark": ""}).want(t, 200, "no accent")
		if a := owner.do("DELETE", "/api/settings/appearance/themes/"+id, nil); a.status != 409 || a.code() != "theme_in_use" {
			t.Errorf("delete in use: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/appearance", map[string]any{"theme_id": ""}).want(t, 200, "built-in")
		owner.do("DELETE", "/api/settings/appearance/themes/"+id, nil).want(t, 200, "delete")
		if a := owner.do("PATCH", "/api/settings/appearance/themes/"+id, map[string]any{"name": "x"}); a.status != 404 {
			t.Errorf("change a deleted theme: %d", a.status)
		}
		for _, action := range []string{"settings.theme_created", "settings.theme_changed", "settings.theme_deleted"} {
			if len(auditActions(t, owner, action)) == 0 {
				t.Errorf("no %s", action)
			}
		}
	})
}

// Each account picks light, dark or system; "" follows the console.
func TestAccountTheme(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		bootMode := func(c *client) string {
			raw := string(c.do("GET", "/console-boot.js", nil).raw)
			var obj map[string]any
			_ = json.Unmarshal([]byte(raw[strings.LastIndex(raw, "({")+1:len(raw)-3]), &obj)
			m, _ := obj["theme_mode"].(string)
			return m
		}
		if m := bootMode(owner); m != "system" {
			t.Errorf("before: %s", m)
		}
		me := owner.do("PATCH", "/api/me", map[string]any{"theme": "dark"}).want(t, 200, "theme").data()
		if me["theme"] != "dark" {
			t.Errorf("me %v", me["theme"])
		}
		if m := bootMode(owner); m != "dark" {
			t.Errorf("own theme: %s", m)
		}
		if m := bootMode(s.client("192.0.2.60")); m != "system" {
			t.Errorf("someone else: %s", m)
		}
		if u := owner.do("GET", "/api/console/bootstrap", nil).data()["user"].(map[string]any); u["theme"] != "dark" {
			t.Errorf("bootstrap user %v", u["theme"])
		}
		if a := owner.do("PATCH", "/api/me", map[string]any{"theme": "sepia"}); a.status != 400 {
			t.Errorf("sepia: %d", a.status)
		}
		owner.do("PATCH", "/api/me", map[string]any{"theme": ""}).want(t, 200, "follow")
		owner.do("PATCH", "/api/settings/appearance", map[string]any{"theme_mode": "light"}).want(t, 200, "console light")
		if m := bootMode(owner); m != "light" {
			t.Errorf("following the console: %s", m)
		}
	})
}

// oldLink is the fake Asterisk, started an hour ago: a file written now is
// newer than its start, so a change of a transport needs a restart.
type oldLink struct{ *pbxLink }

func (l oldLink) Info(context.Context) (ari.Info, error) {
	return ari.Info{Version: "24.0.0", StartedAt: time.Now().Add(-time.Hour)}, nil
}

// A save of the network settings applies Asterisk's configuration and says
// that the SIP port needs a restart of Asterisk.
// networkWithAsterisk is a console on a PBX service over a fake Asterisk
// that has written every file once: the owner, signed in with a recent
// step-up, and the folder of Asterisk's configuration.
func networkWithAsterisk(t *testing.T) (owner *client, dir string) {
	t.Helper()
	db := storetest.Migrated(t)
	dir = t.TempDir()
	env := map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx", "NEOPBX_ASTERISK_CONFIG_DIR": dir}
	source := pbx.NewSettingsSource(func(ctx context.Context) (*config.Config, error) {
		saved, err := db.AllConfig(ctx)
		if err != nil {
			return nil, err
		}
		return config.Load(func(k string) string { return env[k] }, saved)
	}, "test-only-ari-password-0123456789")
	svc, err := pbx.New(pbx.Options{
		ConfigDir: dir, Source: source, Control: &pbxControl{},
		Link: oldLink{&pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
	owner = s.setup()
	owner.stepUp(ownerPassword)
	// The first apply at the start writes every file; take it as done
	deadline := time.Now().Add(5 * time.Second)
	for {
		cfg, _ := owner.do("GET", "/api/pbx/status", nil).data()["config"].(map[string]any)
		if cfg != nil && cfg["revision"] != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no first apply")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return owner, dir
}

func TestNetworkSaveAppliesAndAsksForARestart(t *testing.T) {
	owner, dir := networkWithAsterisk(t)
	a := owner.do("PATCH", "/api/settings/network", map[string]any{"sip_port": 5070}).want(t, 200, "save").data()
	apply, _ := a["apply"].(map[string]any)
	if apply == nil || apply["restart_needed"] != true || apply["error"] != nil {
		t.Fatalf("apply %v", a["apply"])
	}
	found := false
	for _, f := range apply["restart_files"].([]any) {
		found = found || f == "pjsip_transports.conf"
	}
	if !found {
		t.Errorf("restart files %v", apply["restart_files"])
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pjsip_transports.conf"))
	if err != nil || !strings.Contains(string(raw), "5070") {
		t.Errorf("the transports file does not carry the new port: %v", err)
	}
}

// A save that only reloads (the RTP range, in rtp.conf) still says that a
// restart is owed from an earlier save, when the transports file is newer
// than Asterisk's start but the apply no longer lists it (the folder's
// state file of what is owed is gone, as after a failed write of it).
func TestNetworkSaveThatOnlyReloadsStillOwesTheEarlierRestart(t *testing.T) {
	owner, dir := networkWithAsterisk(t)
	owner.do("PATCH", "/api/settings/network", map[string]any{"sip_port": 5070}).want(t, 200, "first save")
	if err := os.Remove(filepath.Join(dir, astconf.PendingFile)); err != nil {
		t.Fatal(err)
	}

	a := owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 10600}).want(t, 200, "second save").data()
	apply, _ := a["apply"].(map[string]any)
	if apply == nil || apply["error"] != nil {
		t.Fatalf("apply %v", a["apply"])
	}
	raw, err := os.ReadFile(filepath.Join(dir, "rtp.conf"))
	if err != nil || !strings.Contains(string(raw), "10600") {
		t.Fatalf("the second save did not write rtp.conf: %v\n%s", err, raw)
	}
	owed := false
	for _, f := range apply["restart_files"].([]any) {
		owed = owed || f == "pjsip_transports.conf"
	}
	if apply["restart_needed"] != true || !owed {
		t.Errorf("the second save says restart_needed %v for %v, want true with the earlier save's pjsip_transports.conf", apply["restart_needed"], apply["restart_files"])
	}
}

// Two writes of themes at the same moment end in the refusal each would
// get alone: a name another admin's create took in the meantime is 409
// theme_name_taken, and picking a theme another admin deletes in the
// meantime is 404 theme_not_found, with the appearance unchanged. On
// SQLite every write waits for the one before, so only PostgreSQL can
// run them at the same time.
func TestThemeWritesAtTheSameTimeKeepTheirRefusals(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		if db.Dialect() != store.Postgres {
			// No skip: the PostgreSQL job fails on a skipped test
			return
		}
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		builtin := owner.do("GET", "/api/settings/appearance", nil).data()["builtin"].(map[string]any)
		body := func(name string) map[string]any {
			return map[string]any{"name": name, "light": builtin["light"], "dark": builtin["dark"]}
		}
		// hold runs a statement in a transaction of its own and keeps it
		// open; the returned function commits it.
		hold := func(query string, args ...any) func() {
			ran, release, done := make(chan error, 1), make(chan struct{}), make(chan error, 1)
			go func() {
				done <- db.InTx(t.Context(), func(tx *store.Tx) error {
					_, err := tx.Exec(t.Context(), query, args...)
					ran <- err
					if err != nil {
						return err
					}
					<-release
					return nil
				})
			}()
			if err := <-ran; err != nil {
				t.Fatal(err)
			}
			return func() {
				close(release)
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
		}
		// waitsForLock returns once a statement waits for a row or index
		// entry the held transaction has.
		waitsForLock := func() {
			for range 200 {
				var n int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n > 0 {
					return
				}
				time.Sleep(25 * time.Millisecond)
			}
			t.Fatal("the request never waited for the held transaction")
		}
		send := func(method, path string, b map[string]any) chan answer {
			out := make(chan answer, 1)
			go func() { out <- owner.do(method, path, b) }()
			return out
		}

		now := store.TimeValue(time.Now())
		commit := hold(`INSERT INTO branding_themes (name, light, dark, created_at, updated_at) VALUES ('Harbour', '{}', '{}', ?, ?)`, now, now)
		created := send("POST", "/api/settings/appearance/themes", body("harbour"))
		waitsForLock()
		commit()
		if a := <-created; a.status != 409 || a.code() != "theme_name_taken" {
			t.Errorf("a name taken at the same time: %d %s", a.status, a.raw)
		}

		id := owner.do("POST", "/api/settings/appearance/themes", body("Dock")).want(t, 201, "create").data()["id"].(string)
		n, _ := strconv.ParseInt(id, 10, 64)
		commit = hold(`DELETE FROM branding_themes WHERE id = ?`, n)
		picked := send("PATCH", "/api/settings/appearance", map[string]any{"theme_id": id})
		waitsForLock()
		commit()
		if a := <-picked; a.status != 404 || a.code() != "theme_not_found" {
			t.Errorf("a theme deleted at the same time: %d %s", a.status, a.raw)
		}
		if got := owner.do("GET", "/api/settings/appearance", nil).data()["theme_id"]; got != nil {
			t.Errorf("the appearance points at the deleted theme %v", got)
		}
	})
}

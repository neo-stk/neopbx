package provisioning

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// The values each template lists for the choice settings NeoPBX writes
// (config-template archive of 2026-12-02), copied from their comments.
var grandstreamNewChoices = map[string]map[string][]string{
	"grandstream-ghp630": {
		"account.1.sip.transport":      {"UDP", "TCP", "Tls Or Tcp"},
		"account.1.audio.srtpmode":     {"Disabled", "EnabledButNotForced", "EnabledAndForced", "Optional"},
		"account.1.codec.choice.1":     {"PCMU", "PCMA", "G.726-32", "G.723.1", "G.722", "G.729A/B", "iLBC", "OPUS"},
		"security.minimum.tls.version": {"UNLIMITED", "TLS_1_0", "TLS_1_1", "TLS_1_2"},
		"provisioning.auto.mode":       {"No", "YesUpgradeHourOfDay", "YesUpgradeDayOfWeek", "YesUpgradeMin"},
		"language.gui":                 {"de"},
	},
	"grandstream-wp820": {
		"account.1.sip.transport":  {"UDP", "TCP", "TlsOrTcp"},
		"account.1.audio.srtpMode": {"Disabled", "EnabledButNotForced", "EnabledAndForced", "FollowSIPTransport"},
		"account.1.codec.choice.1": {"PCMU", "PCMA", "G_722", "G_729AOrB", "iLBC", "OPUS"},
		"security.tls.minversion":  {"TLS1.0", "TLS1.1", "TLS1.2", "TLS1.3"},
		"provisioning.auto.mode":   {"No", "CheckEveryDay", "CheckEveryWeek", "CheckbyPeriod"},
		"language.gui":             {"de_DE"},
	},
	"grandstream-wp856": {
		"account.1.sip.transport":  {"UDP", "TCP", "Tls Or Tcp"},
		"account.1.audio.srtpMode": {"Disabled", "EnabledButNotForced", "EnabledAndForced"},
		"security.tls.minversion":  {"TLS1.0", "TLS1.1", "TLS1.2"},
		"provisioning.auto.mode":   {"No", "CheckEveryDay", "CheckEveryWeek", "CheckbyPeriod"},
		"language.gui":             {"de"},
	},
	"grandstream-gxv3470": {
		"account.1.sip.transport":  {"UDP", "TCP", "TlsOrTcp"},
		"account.1.audio.srtpMode": {"Disabled", "EnabledButNotForced", "EnabledAndForced", "Optional"},
		"account.1.codec.choice.1": {"PCMU", "PCMA", "G_726_32", "G_722", "G_729AOrB", "iLBC", "OPUS", "G_722_1C", "G_722_1"},
		"security.tls.minversion":  {"TLS1.0", "TLS1.1", "TLS1.2", "TLS1.3"},
		"provisioning.auto.mode":   {"No", "CheckEveryDay", "CheckEveryWeek", "CheckbyPeriod"},
		"language.gui":             {"de"},
	},
	"grandstream-gxv3370": {
		"account.1.sip.transport":  {"UDP", "TCP", "TlsOrTcp"},
		"account.1.audio.srtpMode": {"Disabled", "EnabledButNotForced", "EnabledAndForced"},
		"account.1.codec.choice.1": {"PCMU", "PCMA", "G_726_32", "G_722", "G_729AOrB", "iLBC", "OPUS"},
		"security.tls.minversion":  {"TLS1.0", "TLS1.1", "TLS1.2"},
		"provisioning.auto.mode":   {"No", "CheckEveryDay", "CheckEveryWeek", "CheckbyPeriod"},
		"language.gui":             {"de"},
	},
}

// TestGrandstreamPhonesWriteTheirTemplatesValues renders each family with
// every transport and SRTP mode and holds the choice settings to the
// values its own template lists; TestFilesUseOnlyTheirFirmwaresSettings
// holds the names.
func TestGrandstreamPhonesWriteTheirTemplatesValues(t *testing.T) {
	c, drivers := testDrivers(t)
	d := drivers["grandstream"]
	mac := macFor("grandstream")
	for id, choices := range grandstreamNewChoices {
		for _, media := range [][2]string{{TransportUDP, SRTPOff}, {TransportTCP, SRTPOff}, {TransportTLS, SRTPOptional}, {TransportTLS, SRTPRequired}} {
			m := c.Model(id)
			p := sampleProfile(id, mac, 2)
			p.Keys, p.Language, p.ResyncMinutes = nil, "de", 1440
			p.Server.Transport, p.Server.SRTP = media[0], media[1]
			p.ProvisioningURL = "https://pbx.example.com/provisioning/7/TOKEN/"
			r, err := d.Render(d.Files(m, mac)[0], RenderInput{Profile: &p, Model: m, MAC: mac})
			if err != nil {
				t.Fatalf("%s: %v", id, err)
			}
			_, params := grandstreamParameters(t, r.Body)
			for name, allowed := range choices {
				if got := one(t, params, name); !slices.Contains(allowed, got) {
					t.Errorf("%s %v: %s = %q, not one of %v", id, media, name, got, allowed)
				}
			}
			// The phone checks who it loads its files from
			checked := 0
			for name, value := range params {
				if n := strings.ToLower(name); (strings.HasPrefix(n, "provisioning.validate") || n == "security.validate.servercertificate") && value[0] == "Yes" {
					checked++
				}
			}
			if checked == 0 {
				t.Errorf("%s does not check the server's certificate", id)
			}
		}
	}
}

// TestTheNewPhonesFetchOnlyTheirOwnFiles: a phone of each new model gets
// its file under its own header, another model's header and a new address
// after the window get nothing, and the file carries the login.
func TestTheNewPhonesFetchOnlyTheirOwnFiles(t *testing.T) {
	for _, tc := range []struct{ model, file, ua, other string }{
		{"grandstream-ghp630w", "cfg000b82aa0001.xml", "Grandstream GHP630W 1.0.1.52 00:0B:82:AA:00:01", "GHP631"},
		{"grandstream-wp820", "cfg000b82aa0001.xml", "Grandstream WP820 1.0.7.90 00:0B:82:AA:00:01", "WP822"},
		{"grandstream-wp856", "cfg000b82aa0001.xml", "Grandstream WP856 1.0.3.16 00:0B:82:AA:00:01", "WP836"},
		{"grandstream-gxv3480", "cfg000b82aa0001.xml", "Grandstream GXV3480 1.0.5.47 00:0B:82:AA:00:01", "GXV3470"},
		{"grandstream-gxv3380", "cfg000b82aa0001.xml", "Grandstream GXV3380 1.0.3.57 00:0B:82:AA:00:01", "GXV3370"},
		{"yealink-t58a", "000b82aa0001.cfg", "Yealink SIP-T58 58.86.0.10 00:0b:82:aa:00:01", "T58W"},
		{"yealink-t58w", "000b82aa0001.cfg", "Yealink SIP-T58W 150.86.0.5 00:0b:82:aa:00:01", "T58"},
		{"yealink-t58v", "000b82aa0001.cfg", "Yealink T58 58.83.0.15 00:0b:82:aa:00:01", "T56A"},
		{"yealink-t56a", "000b82aa0001.cfg", "Yealink SIP-T56A 58.83.0.15 00:0b:82:aa:00:01", "T58"},
		{"yealink-cp965", "000b82aa0001.cfg", "Yealink CP965 143.86.0.5 00:0b:82:aa:00:01", "CP925"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			e := newTestEnv(t)
			ph := e.phone("000b82aa0001", tc.model, "17")
			if got := e.get(e.own(ph, tc.file, tc.ua)); got.status != http.StatusOK || !strings.Contains(got.body, "sip-pass-17") {
				t.Fatalf("own file: %d (%s)", got.status, e.lastFetch().Reason)
			}
			// A phone that cannot fetch over TLS gets no file over HTTP
			plain := e.own(ph, tc.file, tc.ua)
			plain.Secure = false
			if got := e.get(plain); got.status != http.StatusNotFound || e.lastFetch().Reason != ReasonNeedsHTTPS {
				t.Errorf("over plain HTTP: %d (%s)", got.status, e.lastFetch().Reason)
			}
			name := e.svc.Catalog.Model(tc.model).UserAgentModel
			if got := e.get(e.own(ph, tc.file, strings.Replace(tc.ua, name+" ", tc.other+" ", 1))); got.status != http.StatusNotFound || e.lastFetch().Reason != ReasonUserAgent {
				t.Errorf("another model's header: %d (%s)", got.status, e.lastFetch().Reason)
			}
			e.clock.Add(25 * time.Hour)
			late := e.own(ph, tc.file, tc.ua)
			late.Address = "198.51.100.7"
			if got := e.get(late); got.status != http.StatusNotFound || e.lastFetch().Reason != ReasonFirstContact {
				t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
			}
		})
	}
}

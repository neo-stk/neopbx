package calling

import (
	"errors"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/providers"
)

// A generic trunk carries what a provider without a template needs: an
// outbound proxy in front of a registrar that is a SIP domain, and where
// the dialled number arrives.
func TestGenericTrunkTakesAProxyAndTheInboundNumbersPlace(t *testing.T) {
	base := Trunk{ID: 7, Name: "Carrier", TemplateID: GenericTemplate, Transport: "udp", Settings: GenericSettings{
		Mode: "register", Host: "sip.example.net", Username: "03023125000", AuthUsername: "03023125000",
		FromDomain: "sip.example.net", OutboundProxy: "proxy01.example.net", OutboundProxyPort: 5060,
		CallerIDMode: providers.HeaderPAI, NumberFormat: "national",
		InboundSource: "header", InboundHeader: "P-Called-Party-ID",
	}}
	at, profile, err := TrunkConfig(base, "test-only-password", []string{"+493023125000"})
	if err != nil {
		t.Fatal(err)
	}
	if at.OutboundProxy != "proxy01.example.net" || at.OutboundProxyPort != 5060 || at.Host != "sip.example.net" || !at.SendPAI {
		t.Errorf("trunk %+v", at)
	}
	if profile.InboundSource != "header" || profile.InboundHeader != "P-Called-Party-ID" || profile.CallerIDFormat != "national" {
		t.Errorf("profile %+v", profile)
	}
	if err := checkTrunk(base, "test-only-password"); err != nil {
		t.Errorf("checkTrunk: %v", err)
	}

	// Without a source the number is read from the Request-URI
	plain := base
	plain.Settings.InboundSource, plain.Settings.InboundHeader = "", ""
	if _, profile, err := TrunkConfig(plain, "", nil); err != nil || profile.InboundSource != "request_uri" || profile.InboundHeader != "" {
		t.Errorf("no source: %+v %v", profile, err)
	}
	to := plain
	to.Settings.InboundSource = "to"
	if _, profile, err := TrunkConfig(to, "", nil); err != nil || profile.InboundSource != "to" {
		t.Errorf("to: %+v %v", profile, err)
	}

	for name, change := range map[string]func(*GenericSettings){
		"an unknown source":            func(g *GenericSettings) { g.InboundSource = "via" },
		"a header source without name": func(g *GenericSettings) { g.InboundHeader = "" },
		"a header name with a colon":   func(g *GenericSettings) { g.InboundHeader = "X-Number: 1" },
		"a header for the To source":   func(g *GenericSettings) { g.InboundSource = "to" },
	} {
		bad := base
		change(&bad.Settings)
		if _, _, err := TrunkConfig(bad, "", nil); !errors.Is(err, ErrTrunkInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// astconf checks the proxy's host and port
	bad := base
	bad.Settings.OutboundProxy = "proxy with space"
	if err := checkTrunk(bad, "test-only-password"); !errors.Is(err, ErrTrunkInvalid) {
		t.Errorf("a bad proxy host: %v", err)
	}
	bad = base
	bad.Settings.OutboundProxy, bad.Settings.OutboundProxyPort = "", 5060
	if err := checkTrunk(bad, "test-only-password"); !errors.Is(err, ErrTrunkInvalid) {
		t.Errorf("a proxy port without a proxy: %v", err)
	}
}

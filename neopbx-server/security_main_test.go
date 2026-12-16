package main

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// With NEOPBX_SIP_FIREWALL=off the server never asks the firewall helper
// and Asterisk's list keeps blocked addresses out; otherwise it asks the
// helper on its socket, for this instance (decisions P154, P154a, P154b).
func TestTheSIPFirewallSwitchOffNeverTouchesTheFirewall(t *testing.T) {
	db := storetest.Migrated(t)
	var asked []string
	old := detectFirewall
	detectFirewall = func(_ context.Context, socket, instance string) (security.Firewall, string) {
		asked = append(asked, socket+" "+instance)
		return nil, security.FirewallNoHelper
	}
	t.Cleanup(func() { detectFirewall = old })
	sec := security.New(security.Options{DB: db})

	b := startSIPBlocker(t.Context(), &config.Config{SIPFirewall: "off", SIPFirewallSocket: "/run/x/sock", Instance: "fernhill"}, sec, nil, jobs.New())
	if len(asked) != 0 {
		t.Fatalf("with the switch off the firewall was asked for %v", asked)
	}
	if st := b.Status(); st.Mode != security.SIPBlockACL || st.Reason != security.FirewallOff {
		t.Errorf("with the switch off: %+v", st)
	}

	b = startSIPBlocker(t.Context(), &config.Config{SIPFirewall: "auto", SIPFirewallSocket: "/run/x/sock", Instance: "fernhill"}, sec, nil, jobs.New())
	if len(asked) != 1 || asked[0] != "/run/x/sock fernhill" {
		t.Fatalf("with the switch on the helper was asked %v, want once on its socket for this instance", asked)
	}
	if st := b.Status(); st.Mode != security.SIPBlockACL || st.Reason != security.FirewallNoHelper {
		t.Errorf("without the helper: %+v", st)
	}
}

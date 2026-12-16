package main

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// With NEOPBX_SIP_FIREWALL=off the server never asks for the firewall and
// Asterisk's list keeps blocked addresses out; otherwise it asks once, for
// a table named after this server (decisions P154, P154a).
func TestTheSIPFirewallSwitchOffNeverTouchesTheFirewall(t *testing.T) {
	db := storetest.Migrated(t)
	var asked []string
	old := detectFirewall
	detectFirewall = func(_ context.Context, table string) (security.Firewall, string) {
		asked = append(asked, table)
		return nil, security.FirewallNoNFT
	}
	t.Cleanup(func() { detectFirewall = old })
	sec := security.New(security.Options{DB: db})

	b := startSIPBlocker(t.Context(), &config.Config{SIPFirewall: "off"}, db, sec, nil, jobs.New())
	if len(asked) != 0 {
		t.Fatalf("with the switch off the firewall was asked for %v", asked)
	}
	if st := b.Status(); st.Mode != security.SIPBlockACL || st.Reason != security.FirewallOff {
		t.Errorf("with the switch off: %+v", st)
	}

	b = startSIPBlocker(t.Context(), &config.Config{}, db, sec, nil, jobs.New())
	if len(asked) != 1 || !strings.HasPrefix(asked[0], security.FirewallTablePrefix) || len(asked[0]) <= len(security.FirewallTablePrefix) {
		t.Fatalf("with the switch on the firewall was asked for %v, want once for this server's table", asked)
	}
	if st := b.Status(); st.Reason != security.FirewallNoNFT {
		t.Errorf("without nft: %+v", st)
	}
	// The same server asks for the same table the next time
	startSIPBlocker(t.Context(), &config.Config{}, db, sec, nil, jobs.New())
	if len(asked) != 2 || asked[1] != asked[0] {
		t.Errorf("a second start asked for %v", asked)
	}
}

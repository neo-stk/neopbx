package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// With NEOPBX_SIP_FIREWALL=off the server does not use the firewall
// helper and Asterisk's list keeps blocked addresses out; it only asks a
// helper that still runs to remove its table, which would no longer follow
// the list. Otherwise it asks the helper on its socket, for this instance
// (decisions P154, P154a, P154b, P154c).
func TestTheSIPFirewallSwitchOffNeverTouchesTheFirewall(t *testing.T) {
	db := storetest.Migrated(t)
	var asked []string
	removed := make(chan string, 4)
	old, oldRemove := detectFirewall, removeFirewallTable
	detectFirewall = func(_ context.Context, socket, instance string) (security.Firewall, string) {
		asked = append(asked, socket+" "+instance)
		return nil, security.FirewallNoHelper
	}
	removeFirewallTable = func(_ context.Context, socket, instance string) error {
		removed <- socket + " " + instance
		return nil
	}
	t.Cleanup(func() { detectFirewall, removeFirewallTable = old, oldRemove })
	sec := security.New(security.Options{DB: db})

	b := startSIPBlocker(t.Context(), &config.Config{SIPFirewall: "off", SIPFirewallSocket: "/run/x/sock", Instance: "fernhill"}, sec, nil, nil, nil, nil, nil, jobs.New())
	if len(asked) != 0 {
		t.Fatalf("with the switch off the firewall was asked for %v", asked)
	}
	select {
	case got := <-removed:
		if got != "/run/x/sock fernhill" {
			t.Errorf("with the switch off the removal went to %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("with the switch off a helper's table was left to drop what is no longer followed")
	}
	if st := b.Status(); st.Mode != security.SIPBlockACL || st.Reason != security.FirewallOff {
		t.Errorf("with the switch off: %+v", st)
	}

	b = startSIPBlocker(t.Context(), &config.Config{SIPFirewall: "auto", SIPFirewallSocket: "/run/x/sock", Instance: "fernhill"}, sec, nil, nil, nil, nil, nil, jobs.New())
	if len(removed) != 0 {
		t.Errorf("with the switch on the table was removed")
	}
	if len(asked) != 1 || asked[0] != "/run/x/sock fernhill" {
		t.Fatalf("with the switch on the helper was asked %v, want once on its socket for this instance", asked)
	}
	if st := b.Status(); st.Mode != security.SIPBlockACL || st.Reason != security.FirewallNoHelper {
		t.Errorf("without the helper: %+v", st)
	}
}

// With the switch off the server asks for the removal of a helper's table
// until one answers, so a helper that starts after the server loses its old
// table too (decision P154d).
func TestTheSwitchOffRemovesTheTableOfAHelperThatStartsLater(t *testing.T) {
	db := storetest.Migrated(t)
	oldRemove, oldRetry := removeFirewallTable, offRemoveRetry
	asked := make(chan struct{}, 10)
	calls := 0
	removeFirewallTable = func(context.Context, string, string) error {
		calls++
		asked <- struct{}{}
		if calls < 3 {
			return errors.New("dial unix /run/x/sock: connect: no such file or directory")
		}
		return nil
	}
	offRemoveRetry = 10 * time.Millisecond
	t.Cleanup(func() { removeFirewallTable, offRemoveRetry = oldRemove, oldRetry })
	sec := security.New(security.Options{DB: db})
	startSIPBlocker(t.Context(), &config.Config{SIPFirewall: "off", SIPFirewallSocket: "/run/x/sock", Instance: "fernhill"}, sec, nil, nil, nil, nil, nil, jobs.New())
	for i := range 3 {
		select {
		case <-asked:
		case <-time.After(5 * time.Second):
			t.Fatalf("asked %d times, want the removal asked until the helper answers", i)
		}
	}
	select {
	case <-asked:
		t.Error("the removal was asked again after the helper removed its table")
	case <-time.After(100 * time.Millisecond):
	}
}

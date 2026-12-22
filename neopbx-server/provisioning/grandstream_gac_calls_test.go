//go:build calls

package provisioning

import (
	"net/http"
	"testing"
)

// TestAGAC2570ProvisionsAndRegisters walks a GAC2570 on the MAC path: the
// bootstrap names its own folder, its own file holds account 1 under the
// GAC2570's names, and the account registers through Asterisk and calls.
func TestAGAC2570ProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ph := e.env.phone("000b82aa2570", "grandstream-gac2570", "a1")
	folder, err := e.env.svc.PhoneURL(e.env.set, ph)
	must(t, err)
	macPath, err := e.env.svc.MACURL(e.env.set)
	must(t, err)
	gac := e.phone("Grandstream GAC2570 1.0.3.38 00:0B:82:AA:25:70", nil)
	status, body := gac.fetch(macPath + "cfg000b82aa2570.xml")
	if status != http.StatusOK {
		t.Fatalf("the bootstrap: HTTP %d", status)
	}
	if _, p := grandstreamParameters(t, []byte(body)); one(t, p, "provisioning.config.serverPath") != folder {
		t.Fatalf("the bootstrap points to %q, not %q", one(t, p, "provisioning.config.serverPath"), folder)
	}
	status, body = gac.fetch(folder + "cfg000b82aa2570.xml")
	if status != http.StatusOK {
		t.Fatalf("the own file: HTTP %d", status)
	}
	_, p := grandstreamParameters(t, []byte(body))
	if got := one(t, p, "account.1.sip.transport"); got != "UDP" {
		t.Fatalf("transport %s", got)
	}
	alice := e.register(one(t, p, "account.1.sip.subscriber.userId"), one(t, p, "account.1.sip.subscriber.password"), one(t, p, "account.1.sip.server.1.address"))
	e.callBob(alice)
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestAnAndroidVideoPhoneProvisionsAndRegisters does the same for a
// GXV3480, which shares the GAC2570's names but not its TLS and codec
// values.
func TestAnAndroidVideoPhoneProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ph := e.env.phone("000b82aa3480", "grandstream-gxv3480", "a1")
	folder, err := e.env.svc.PhoneURL(e.env.set, ph)
	must(t, err)
	gxv := e.phone("Grandstream GXV3480 1.0.5.47 00:0B:82:AA:34:80", nil)
	status, body := gxv.fetch(folder + "cfg000b82aa3480.xml")
	if status != http.StatusOK {
		t.Fatalf("the own file: HTTP %d", status)
	}
	_, p := grandstreamParameters(t, []byte(body))
	alice := e.register(one(t, p, "account.1.sip.subscriber.userId"), one(t, p, "account.1.sip.subscriber.password"), one(t, p, "account.1.sip.server.1.address"))
	e.callBob(alice)
	must(t, alice.Unregister(e.pbx.Context()))
}

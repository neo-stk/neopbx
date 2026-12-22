package console

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A device set to TLS runs on UDP while the server does not offer SIP over
// TLS (#2573): TLS is offered once the configuration writes the listener
// and the running Asterisk has it, which it builds when it starts. The
// phones whose devices' endpoints moved are told to fetch their files
// (the check-sync NOTIFY) only after Asterisk took the configuration,
// exactly once, and Admin Home says that devices set to TLS run without
// it: with the restart of Asterisk while the listener is written, with
// the certificates while SIP over TLS is off.
func TestPhonesMoveWithSIPOverTLSAndHomeSaysWhileItIsOff(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		n := &notified{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
		owner := s.setup()
		sales := s.department(owner, "Sales")
		owner.stepUp(ownerPassword)
		phone := func(number, mac string) (string, string) {
			ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Desk " + number, "department_id": sales}).
				want(t, 201, "extension").data()["id"]
			made := owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "yealink-t54w",
				"new_device": map[string]any{"extension_id": ext}}).want(t, 201, "phone").data()
			return made["id"].(string), made["device_id"].(string)
		}
		// A new phone's device takes provisioning's transport, TLS
		onTLS, tlsDev := phone("201", "001565aabb30")
		onUDP, udpDev := phone("202", "001565aabb31")
		if _, err := db.Exec(ctx, `UPDATE devices SET transport = 'udp' WHERE id = ?`, udpDev); err != nil {
			t.Fatal(err)
		}
		// A disabled device set to TLS runs nowhere and does not count
		_, offDev := phone("203", "001565aabb32")
		if _, err := db.Exec(ctx, `UPDATE devices SET enabled = 0 WHERE id = ?`, offDev); err != nil {
			t.Fatal(err)
		}

		calls := s.srv.Deps().Calling
		on, off := astconf.Offer{UDP: true, TCP: true, TLS: true}, astconf.Offer{UDP: true, TCP: true}
		// Asterisk's configuration is written with the TLS listener or
		// without, Asterisk has it or not, and Asterisk takes it or the
		// apply fails
		write := func(written, served, taken bool) {
			t.Helper()
			cfg := astconf.Defaults()
			cfg.System.ARIPassword = "test-only-ari-password"
			if written {
				cfg.System.TLS.Enabled = true
				cfg.System.TLSCertFile, cfg.System.TLSKeyFile = "/etc/asterisk/keys/test.pem", "/etc/asterisk/keys/test.pem"
			}
			m := pbx.Model{Asterisk: cfg}
			if err := calls.Part().Fill(pbx.WithServesTLS(ctx, served), &m); err != nil {
				t.Fatal(err)
			}
			if taken {
				calls.Applied(m)
			}
		}
		// Both phones fetched their files under the offer
		fetched := func(o astconf.Offer) {
			t.Helper()
			ep, err := mediaconf.PhoneEndpoints(ctx, db, o)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{onTLS, onUDP} {
				if _, err := db.Exec(ctx, `UPDATE phones SET last_fetch_at = ?, served_endpoint = ? WHERE id = ?`,
					store.TimeValue(time.Now()), ep[id], id); err != nil {
					t.Fatal(err)
				}
			}
		}
		// The audit entries of the phones told, which are written after
		// each NOTIFY
		entries := 0
		audited := func() (n int) {
			t.Helper()
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'phone.resynced' AND target_id = ? AND details LIKE '%endpoint_changed%' AND details LIKE '%"name":%'`,
				onTLS).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		told := func(step string, want ...string) {
			t.Helper()
			var got []string
			entries += len(want)
			for deadline := time.Now().Add(5 * time.Second); len(got) < len(want) && time.Now().Before(deadline); {
				got = append(got, n.take()...)
				time.Sleep(20 * time.Millisecond)
			}
			time.Sleep(200 * time.Millisecond)
			got = append(got, n.take()...)
			for deadline := time.Now().Add(5 * time.Second); audited() < entries && time.Now().Before(deadline); {
				time.Sleep(20 * time.Millisecond)
			}
			for i := range want {
				want[i] = provisioning.NotifyCheckSync + " " + astconf.DeviceEndpoint(want[i])
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: NOTIFYs %v, want %v", step, got, want)
			}
		}
		// The transport the TLS phone's file gives now
		file := func(step, want string) {
			t.Helper()
			id, _ := strconv.ParseInt(tlsDev, 10, 64)
			ep, err := mediaconf.DeviceEndpoint(ctx, db, calls.Offer(), id)
			if err != nil || ep.Transport != want {
				t.Errorf("%s: the file says %q (%v), want %s", step, ep.Transport, err, want)
			}
		}
		home := func() map[string]any {
			t.Helper()
			h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			return homeAttentionMap(t, h)[overview.AttentionDevicesWithoutTLS]
		}
		homeSays := func(step, cause, href string) {
			t.Helper()
			item := home()
			if item == nil || item["count"] != float64(1) || item["severity"] != overview.SeverityWarning ||
				item["href"] != href || item["details"].(map[string]any)["cause"] != cause {
				t.Errorf("%s: %v, want count 1, cause %s, href %s", step, item, cause, href)
			}
		}

		fetched(on)
		write(true, true, true)
		told("the first configuration, files current")
		if item := home(); item != nil {
			t.Errorf("TLS on: %v", item)
		}

		write(false, true, true)
		told("SIP over TLS went off", tlsDev)
		file("SIP over TLS off", "udp")
		homeSays("SIP over TLS off", "off", "/admin/settings/network#certificate-in-use")
		var stored string
		if err := db.QueryRow(ctx, `SELECT transport FROM devices WHERE id = ?`, tlsDev).Scan(&stored); err != nil || stored != "tls" {
			t.Errorf("the stored transport is %q (%v), want tls", stored, err)
		}

		fetched(off)
		write(false, true, true)
		told("the same offer again")

		// Switched on while Asterisk runs: written, not served
		write(true, false, true)
		told("TLS written, Asterisk without it")
		file("TLS written, Asterisk without it", "udp")
		homeSays("TLS written, Asterisk without it", "restart", "/admin/settings/network#phone-engine")

		// Asterisk restarted with the listener, and the apply failed
		write(true, true, false)
		told("the apply failed")
		file("the apply failed", "udp")

		write(true, true, true)
		told("Asterisk took TLS", tlsDev)
		file("Asterisk took TLS", "tls")
		if item := home(); item != nil {
			t.Errorf("TLS back on: %v", item)
		}
		if n := audited(); n != 2 {
			t.Errorf("audited resyncs of the TLS phone: %d, want 2", n)
		}
	})
}

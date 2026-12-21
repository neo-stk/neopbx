package console

import (
	"context"
	"slices"
	"sync"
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
// TLS (#2573). When SIP over TLS goes off or comes on, exactly the phones
// whose devices' endpoints moved are told to fetch their files (the
// check-sync NOTIFY), and Admin Home says that devices set to TLS run
// without it, until it is back.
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

		calls := s.srv.Deps().Calling
		on, off := astconf.Offer{UDP: true, TCP: true, TLS: true}, astconf.Offer{UDP: true, TCP: true}
		var mu sync.Mutex
		now := on
		calls.SetOffer(func() astconf.Offer {
			mu.Lock()
			defer mu.Unlock()
			return now
		})
		// Asterisk's configuration is written with the offer
		write := func(o astconf.Offer) {
			t.Helper()
			mu.Lock()
			now = o
			mu.Unlock()
			cfg := astconf.Defaults()
			cfg.System.ARIPassword = "test-only-ari-password"
			if o.TLS {
				cfg.System.TLS.Enabled = true
				cfg.System.TLSCertFile, cfg.System.TLSKeyFile = "/etc/asterisk/keys/test.pem", "/etc/asterisk/keys/test.pem"
			}
			m := pbx.Model{Asterisk: cfg}
			if err := calls.Part().Fill(ctx, &m); err != nil {
				t.Fatal(err)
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
		told := func(step string, want ...string) {
			t.Helper()
			var got []string
			for deadline := time.Now().Add(5 * time.Second); len(got) < len(want) && time.Now().Before(deadline); {
				got = append(got, n.take()...)
				time.Sleep(20 * time.Millisecond)
			}
			time.Sleep(200 * time.Millisecond)
			got = append(got, n.take()...)
			for i := range want {
				want[i] = provisioning.NotifyCheckSync + " " + astconf.DeviceEndpoint(want[i])
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: NOTIFYs %v, want %v", step, got, want)
			}
		}
		home := func() map[string]any {
			t.Helper()
			h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			return homeAttentionMap(t, h)[overview.AttentionDevicesWithoutTLS]
		}

		fetched(on)
		write(on)
		told("the first configuration, files current")
		if item := home(); item != nil {
			t.Errorf("TLS on: %v", item)
		}

		write(off)
		told("SIP over TLS went off", tlsDev)
		item := home()
		if item == nil || item["count"] != float64(1) || item["severity"] != overview.SeverityWarning ||
			item["href"] != "/admin/settings/network#certificate-in-use" {
			t.Errorf("TLS off: %v", item)
		}
		var stored string
		if err := db.QueryRow(ctx, `SELECT transport FROM devices WHERE id = ?`, tlsDev).Scan(&stored); err != nil || stored != "tls" {
			t.Errorf("the stored transport is %q (%v), want tls", stored, err)
		}

		fetched(off)
		write(off)
		told("the same offer again")
		write(on)
		told("SIP over TLS came on", tlsDev)
		if item := home(); item != nil {
			t.Errorf("TLS back on: %v", item)
		}
		var audited int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'phone.resynced' AND target_id = ? AND details LIKE '%endpoint_changed%'`,
			onTLS).Scan(&audited); err != nil || audited != 2 {
			t.Errorf("audited resyncs of the TLS phone: %d (%v), want 2", audited, err)
		}
	})
}

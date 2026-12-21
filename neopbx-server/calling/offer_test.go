package calling

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A device is never left out of Asterisk for its transport: one set to TLS
// runs on UDP while the server does not offer SIP over TLS, on TCP when
// only TCP is offered, and on TLS once the configuration writes the TLS
// listener and the running Asterisk has it (#2573). The store's offer is
// that of the last configuration Asterisk took (Applied): a configuration
// that was not applied changes nothing, and the OnOffer functions hear of
// the first applied offer and of each change, not of the same offer
// again.
func TestPartRunsATLSDeviceOnATransportTheServerOffers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var dev int64
		f.tx(func(tx *store.Tx) error {
			x, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "201", DepartmentID: f.main, Name: "Alice", Enabled: true})
			if err != nil {
				return err
			}
			dev, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Transport: "tls", Enabled: true})
			return err
		})
		f.s.SetOffer(func() astconf.Offer { return astconf.Offer{UDP: true, TCP: true, TLS: true} })
		heard := make(chan astconf.Offer, 10)
		f.s.OnOffer(func(o astconf.Offer) { heard <- o })
		withTLS := func(s *astconf.System) {
			s.TLS.Enabled = true
			s.TLSCertFile, s.TLSKeyFile = "/etc/asterisk/keys/test.pem", "/etc/asterisk/keys/test.pem"
		}
		// fill writes a configuration with the running Asterisk having
		// the TLS transport or not
		fill := func(step string, served bool, change func(s *astconf.System), want astconf.Transport) pbx.Model {
			t.Helper()
			cfg := astconf.Defaults()
			cfg.System.ARIPassword = "test-only-ari-password"
			cfg.Modules = pbx.Modules()
			change(&cfg.System)
			m := pbx.Model{Asterisk: cfg}
			if err := f.s.Part().Fill(pbx.WithServesTLS(context.Background(), served), &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Asterisk.Devices) != 1 || m.Asterisk.Devices[0].ID != idText(dev) || m.Asterisk.Devices[0].Transport != want {
				t.Fatalf("%s: devices in Asterisk %+v, want %s on %s", step, m.Asterisk.Devices, idText(dev), want)
			}
			return m
		}
		heardNext := func(step string, want astconf.Offer) {
			t.Helper()
			select {
			case got := <-heard:
				if got != want {
					t.Errorf("%s: heard %+v, want %+v", step, got, want)
				}
			case <-time.After(5 * time.Second):
				t.Errorf("%s: nothing heard", step)
			}
		}
		heardNothing := func(step string) {
			t.Helper()
			select {
			case o := <-heard:
				t.Errorf("%s: heard %+v", step, o)
			case <-time.After(100 * time.Millisecond):
			}
		}
		offer := func(step string, want astconf.Offer, waits bool) {
			t.Helper()
			if got := f.s.Offer(); got != want {
				t.Errorf("%s: the store offers %+v, want %+v", step, got, want)
			}
			if got := f.s.TLSWaitsForRestart(); got != waits {
				t.Errorf("%s: TLS waits for a restart: %v, want %v", step, got, waits)
			}
		}
		plain, all, tcp := astconf.Offer{UDP: true, TCP: true}, astconf.Offer{UDP: true, TCP: true, TLS: true}, astconf.Offer{TCP: true}

		m := fill("TLS off", true, func(*astconf.System) {}, astconf.TransportUDP)
		heardNothing("written, not applied")
		offer("before the first apply", all, false)
		f.s.Applied(m)
		heardNext("the first configuration", plain)
		offer("TLS off", plain, false)

		f.s.Applied(fill("TLS off again", true, func(*astconf.System) {}, astconf.TransportUDP))
		heardNothing("the same offer again")

		// SIP over TLS is written, Asterisk builds the listener at its
		// next start: the device stays on UDP
		f.s.Applied(fill("TLS written, Asterisk without it", false, withTLS, astconf.TransportUDP))
		heardNothing("TLS written, Asterisk without it")
		offer("TLS written, Asterisk without it", plain, true)

		// After the restart: an apply that failed leaves the store's offer
		fill("TLS in Asterisk, the apply failed", true, withTLS, astconf.TransportTLS)
		heardNothing("a failed apply")
		offer("a failed apply", plain, true)

		f.s.Applied(fill("TLS in Asterisk", true, withTLS, astconf.TransportTLS))
		heardNext("TLS came on", all)
		offer("TLS on", all, false)

		f.s.Applied(fill("only TCP", true, func(s *astconf.System) { s.UDP.Enabled = false }, astconf.TransportTCP))
		heardNext("TLS and UDP went off", tcp)
		offer("only TCP", tcp, false)
	})
}

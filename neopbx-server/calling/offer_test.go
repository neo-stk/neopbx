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
// only TCP is offered, and on TLS once it is (#2573). The OnOffer
// functions hear of the first offer and of each change, not of a
// configuration written with the same offer again.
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
		heard := make(chan astconf.Offer, 10)
		f.s.OnOffer(func(o astconf.Offer) { heard <- o })
		fill := func(step string, change func(s *astconf.System), want astconf.Transport) {
			t.Helper()
			cfg := astconf.Defaults()
			cfg.System.ARIPassword = "test-only-ari-password"
			cfg.Modules = pbx.Modules()
			if cfg.System.TLS.Enabled {
				cfg.System.TLSCertFile, cfg.System.TLSKeyFile = "/etc/asterisk/keys/test.pem", "/etc/asterisk/keys/test.pem"
			}
			change(&cfg.System)
			m := pbx.Model{Asterisk: cfg}
			if err := f.s.Part().Fill(context.Background(), &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Asterisk.Devices) != 1 || m.Asterisk.Devices[0].ID != idText(dev) || m.Asterisk.Devices[0].Transport != want {
				t.Fatalf("%s: devices in Asterisk %+v, want %s on %s", step, m.Asterisk.Devices, idText(dev), want)
			}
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
		fill("TLS off", func(*astconf.System) {}, astconf.TransportUDP)
		heardNext("the first configuration", astconf.Offer{UDP: true, TCP: true})
		fill("TLS off again", func(*astconf.System) {}, astconf.TransportUDP)
		fill("only TCP", func(s *astconf.System) { s.UDP.Enabled = false }, astconf.TransportTCP)
		heardNext("UDP went off", astconf.Offer{TCP: true})
		fill("TLS on", func(s *astconf.System) {
			s.TLS.Enabled = true
			s.TLSCertFile, s.TLSKeyFile = "/etc/asterisk/keys/test.pem", "/etc/asterisk/keys/test.pem"
		}, astconf.TransportTLS)
		heardNext("TLS came on", astconf.Offer{UDP: true, TCP: true, TLS: true})
		select {
		case o := <-heard:
			t.Errorf("heard %+v for a configuration with the same offer", o)
		case <-time.After(100 * time.Millisecond):
		}
	})
}

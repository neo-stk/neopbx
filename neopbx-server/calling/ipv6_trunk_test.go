package calling

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A line to an IPv6 address (#1134) is saved, and stays out of Asterisk
// while SIP over IPv6 is off, so the rest still applies.
func TestPartLeavesOutAnIPv6TrunkWhileIPv6IsOff(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var id int64
		f.tx(func(tx *store.Tx) error {
			var err error
			id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "IPv6 line", TemplateID: GenericTemplate, Transport: "udp", Enabled: true,
				Settings: GenericSettings{Mode: "address", Host: "2001:db8::20", CallerIDMode: "from", NumberFormat: "national"}}, "")
			return err
		})
		fill := func(ipv6 string) []astconf.Trunk {
			cfg := astconf.Defaults()
			cfg.System.ARIPassword = "test-only-ari-password"
			cfg.System.IPv6Address = ipv6
			cfg.Modules = pbx.Modules()
			m := pbx.Model{Asterisk: cfg}
			if err := f.s.Part().Fill(context.Background(), &m); err != nil {
				t.Fatal(err)
			}
			if _, err := astconf.Render(m.Asterisk); err != nil {
				t.Fatalf("render with IPv6 %q: %v", ipv6, err)
			}
			return m.Asterisk.Trunks
		}
		if trunks := fill(""); len(trunks) != 0 {
			t.Fatalf("IPv6 off: %d trunks in Asterisk, want none", len(trunks))
		}
		trunks := fill("::")
		if len(trunks) != 1 || trunks[0].ID != idText(id) || !trunks[0].IPv6() {
			t.Fatalf("IPv6 on: %+v", trunks)
		}
	})
}

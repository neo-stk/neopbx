package calling

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A line that signs in for a whole block of numbers does so only on an
// Asterisk that can (#211): an older one would drop the registration, so
// there the line signs in for its one number, as before.
func TestALineSignsInForABlockOnlyWhereAsteriskCan(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "Block", TemplateID: GenericTemplate, Transport: "udp", Enabled: true,
				Settings: GenericSettings{Mode: "register", Host: "sip.example.com", Username: "block", BulkRegistration: true}}, "test-only-password")
			return err
		})
		for _, can := range []bool{true, false} {
			m := pbx.Model{Asterisk: astconf.Defaults()}
			if err := f.s.Part().Fill(pbx.WithBulkRegistration(context.Background(), can), &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Asterisk.Trunks) != 1 || m.Asterisk.Trunks[0].BulkRegistration != can {
				t.Errorf("Asterisk can: %v: the lines %+v", can, m.Asterisk.Trunks)
			}
		}
	})
}

package calling

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The failsafe's sounds, which the prompts' part fills (#232), stay when
// this part fills the rest of the emergency settings after it: the order
// of the parts does not matter.
func TestTheFailsafeSoundsStayWhateverPartRunsFirst(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.genericTrunk("Carrier A")
		f.s.Changed()
		sounds := astconf.FailsafeSounds{Refused: []string{"/m/failsafe"}, NoRoute: []string{"/m/no_route"}}
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.Emergency.Sounds = sounds
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		got := m.Asterisk.Emergency.Sounds
		if !slices.Equal(got.Refused, sounds.Refused) || !slices.Equal(got.NoRoute, sounds.NoRoute) {
			t.Errorf("the calling part dropped the failsafe's sounds: %+v", got)
		}
		if len(m.Asterisk.Emergency.Route) == 0 {
			t.Error("the calling part wrote no emergency route")
		}
	})
}

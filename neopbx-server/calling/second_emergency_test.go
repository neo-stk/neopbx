package calling

import (
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The failsafe tries a line's second server right after the line, with
// the same caller ID, as the engine does: through the store and the real
// configuration, the server's route and the dialplan Asterisk loads name
// trk-<id>-2 next to trk-<id> (#213).
func TestTheFailsafeTriesALinesSecondServerRightAfterTheLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var a int64
		f.tx(func(tx *store.Tx) error {
			var err error
			a, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
				Name: "Carrier A", TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
				Settings: GenericSettings{Mode: "address", Host: "192.0.2.10", Port: 5060, CallerIDMode: "pai",
					SecondServer: &SecondServer{Host: "192.0.2.20"}},
			}, "")
			return err
		})
		b := f.genericTrunk("Carrier B")
		f.s.Changed()
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatalf("the configuration is refused: %v", err)
		}
		var got []string
		for _, h := range m.Asterisk.Emergency.Route {
			got = append(got, h.Endpoint()+" "+h.CallerID)
		}
		cid := m.Asterisk.Emergency.Route[0].CallerID
		want := []string{"trk-" + idText(a) + " " + cid, "trk-" + idText(a) + "-2 " + cid, "trk-" + idText(b) + " " + cid}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("failsafe route %v, want %v", got, want)
		}
		ext := string(files[astconf.FileExtensions])
		if !strings.Contains(ext, "Set("+astconf.EmergencyTrunkVar+"2=trk-"+idText(a)+"-2)") ||
			!strings.Contains(ext, "Set("+astconf.EmergencyTrunkVar+"3=trk-"+idText(b)+")") {
			t.Errorf("the failsafe dialplan does not try the second server second:\n%s", ext)
		}
	})
}

// The 256 hops of an emergency route count the second servers: 129 lines
// with one each keep the first 128 lines with both servers, each second
// right after its line.
func TestTheEmergencyRouteCapCountsTheSecondServers(t *testing.T) {
	trunks := map[string]astconf.Trunk{}
	var route []astconf.EmergencyHop
	for i := range 129 {
		id := strconv.Itoa(1000 + i)
		trunks[id] = astconf.Trunk{ID: id, Mode: astconf.TrunkAddress, Second: &astconf.TrunkServer{Host: "192.0.2.20"}}
		route = append(route, astconf.EmergencyHop{TrunkID: id, CallerID: "+493023125000"})
	}
	trunks["peer"] = astconf.Trunk{ID: "peer", Mode: astconf.TrunkPeer, Second: &astconf.TrunkServer{Host: "192.0.2.21"}}
	got := offeredHops(append([]astconf.EmergencyHop{{TrunkID: "peer"}}, route...), trunks)
	if len(got) != astconf.MaxEmergencyHops {
		t.Fatalf("%d hops, want %d", len(got), astconf.MaxEmergencyHops)
	}
	if got[0].TrunkID != "peer" || got[0].Second || got[1].TrunkID != "1000" || got[1].Second {
		t.Errorf("a peer line got a second hop: %+v %+v", got[0], got[1])
	}
	for i := 1; i+1 < len(got); i += 2 {
		if got[i].Second || !got[i+1].Second || got[i].TrunkID != got[i+1].TrunkID || got[i+1].CallerID != got[i].CallerID {
			t.Fatalf("hops %d and %d: %+v %+v, want a line and then its second server", i, i+1, got[i], got[i+1])
		}
	}
	if got[255].TrunkID != "1127" || got[255].Second {
		t.Errorf("last hop %+v, want line 1127 itself (its second server is past the cap)", got[255])
	}
}

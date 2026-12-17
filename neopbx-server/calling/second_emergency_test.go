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

// The 256 hops of an emergency route keep every line first: second
// servers fill only the room the lines leave, each right after its line,
// the earliest lines' first. 200 lines with second servers keep all 200
// and 56 second servers; 129 keep all 129 and 127 (#213, review 95).
func TestTheEmergencyRouteCapKeepsEveryLineBeforeSecondServers(t *testing.T) {
	for _, c := range []struct{ lines, seconds int }{{200, 56}, {129, 127}, {100, 100}} {
		trunks := map[string]astconf.Trunk{}
		var route []astconf.EmergencyHop
		for i := range c.lines {
			id := strconv.Itoa(1000 + i)
			trunks[id] = astconf.Trunk{ID: id, Mode: astconf.TrunkAddress, Second: &astconf.TrunkServer{Host: "192.0.2.20"}}
			route = append(route, astconf.EmergencyHop{TrunkID: id, CallerID: "+493023125000"})
		}
		got := offeredHops(route, trunks)
		lines, seconds := 0, 0
		for i, h := range got {
			if !h.Second {
				if h.TrunkID != strconv.Itoa(1000+lines) {
					t.Fatalf("%d lines: hop %d is line %s, want line %d", c.lines, i, h.TrunkID, 1000+lines)
				}
				lines++
				continue
			}
			seconds++
			if i == 0 || got[i-1].TrunkID != h.TrunkID || got[i-1].Second || h.CallerID != got[i-1].CallerID {
				t.Fatalf("%d lines: second server of %s at hop %d is not right after its line", c.lines, h.TrunkID, i)
			}
			if n, _ := strconv.Atoi(h.TrunkID); n-1000 >= c.seconds {
				t.Fatalf("%d lines: line %s has a second hop, a later line than the first %d", c.lines, h.TrunkID, c.seconds)
			}
		}
		if lines != c.lines || seconds != c.seconds || len(got) > astconf.MaxEmergencyHops {
			t.Errorf("%d lines: %d hops, %d lines and %d second servers; want every line and %d second servers",
				c.lines, len(got), lines, seconds, c.seconds)
		}
	}
	// A peer line gets no second hop
	trunks := map[string]astconf.Trunk{"peer": {ID: "peer", Mode: astconf.TrunkPeer, Second: &astconf.TrunkServer{Host: "192.0.2.21"}}}
	if got := offeredHops([]astconf.EmergencyHop{{TrunkID: "peer"}}, trunks); len(got) != 1 {
		t.Errorf("a peer line: %+v", got)
	}
}

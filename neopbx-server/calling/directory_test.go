package calling

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// seedCalling fills a fixture with an extension with two devices, a
// trunk with a DID, rules and the emergency route.
func seedCalling(f *fixture) (ext, dev1, trunk int64) {
	f.t.Helper()
	ext = f.extension("201", f.main)
	trunk = f.genericTrunk("Carrier")
	f.tx(func(tx *store.Tx) error {
		x, _ := GetExtension(f.ctx, tx, ext)
		x.OutboundCallerID = "+493023125001"
		if _, err := f.s.UpdateExtension(f.ctx, tx, x); err != nil {
			return err
		}
		var err error
		if dev1, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true, EmergencyCallerID: "+493023125077"}); err != nil {
			return err
		}
		if _, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Browser", Kind: DeviceWeb, Enabled: true}); err != nil {
			return err
		}
		did, err := f.s.CreateDID(f.ctx, tx, DID{Number: "+493023125001", TrunkID: trunk, DepartmentID: f.main,
			Destination: &Destination{Kind: KindExtension, ID: idText(ext)}})
		if err != nil {
			return err
		}
		if _, err := f.s.CreateInboundRule(f.ctx, tx, InboundRule{DIDID: did, CallerPattern: "anonymous",
			Destination: Destination{Kind: KindExtension, ID: idText(ext)}}); err != nil {
			return err
		}
		if _, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "All", TrunkIDs: []string{idText(trunk)}}); err != nil {
			return err
		}
		if _, err := f.s.CreateBlockedNumber(f.ctx, tx, BlockedNumber{Pattern: "+4930231259*", Direction: BlockBoth}); err != nil {
			return err
		}
		if err := tx.QueryRow(f.ctx, `SELECT 1`).Scan(new(int)); err != nil {
			return err
		}
		return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(trunk), "+493023125000")
	})
	if err := f.s.SeedRefusedRanges(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	return ext, dev1, trunk
}

func TestDirectoryAnswersFromTheStoreAndForgetsOnChange(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ext, dev1, trunk := seedCalling(f)
		dir := f.s.Directory()
		ctx := context.Background()
		dest, err := dir.ResolveNumber(ctx, "201")
		if err != nil || dest.Kind != engine.DestinationExtension || dest.Extension.ID != idText(ext) ||
			dest.Extension.OutboundCallerID != "+493023125001" || dest.Extension.DepartmentID != idText(f.main) {
			t.Fatalf("201: %+v %v", dest, err)
		}
		dev, err := dir.DeviceByResource(ctx, "dev-"+idText(dev1))
		if err != nil || dev.ExtensionID != idText(ext) || dev.EmergencyCallerID != "+493023125077" {
			t.Fatalf("device: %+v %v", dev, err)
		}
		devs, _ := dir.Devices(ctx, idText(ext))
		if len(devs) != 2 {
			t.Fatalf("devices %+v", devs)
		}
		r, err := dir.Routing(ctx)
		if err != nil || r.Plan.Country != "DE" || r.AreaCode != "30" || len(r.Trunks) != 1 || len(r.Outbound) != 1 ||
			len(r.Blocked) != 1 || len(r.Refused) == 0 || r.Emergency.TrunkID != idText(trunk) || len(r.Inbound) != 1 {
			t.Fatalf("routing %+v %v", r, err)
		}
		tr := r.Trunks[idText(trunk)]
		if tr.NetworkHeader != "pai" || tr.MainNumber != "+493023125001" || r.DIDs["+493023125001"].Destination.ID != idText(ext) {
			t.Fatalf("trunk %+v", tr)
		}
		// The same answers decide a call.
		d, err := engine.Decide(ctx, dir, r, dest.Extension, dev, "030 23125555", false)
		if err != nil || d.Kind != engine.DecideOutbound || d.Trunks[0].CallerIDE164 != "+493023125001" {
			t.Fatalf("decision %+v %v", d, err)
		}
		// A change reaches the directory after Changed, not before.
		f.tx(func(tx *store.Tx) error {
			x, _ := GetExtension(f.ctx, tx, ext)
			x.Number = "205"
			_, err := f.s.UpdateExtension(f.ctx, tx, x)
			return err
		})
		if _, err := dir.ResolveNumber(ctx, "201"); err != nil {
			t.Fatal("the cache was dropped without Changed")
		}
		f.s.Changed()
		if _, err := dir.ResolveNumber(ctx, "201"); err != engine.ErrUnknown {
			t.Fatalf("201 after the renumber: %v", err)
		}
		if _, err := dir.ResolveNumber(ctx, "205"); err != nil {
			t.Fatalf("205: %v", err)
		}
	})
}

func TestPartWritesWhatAsteriskNeeds(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ext, dev1, trunk := seedCalling(f)
		var t2, salesDev int64
		f.tx(func(tx *store.Tx) error {
			// Sales has its own emergency trunk; the fallback rings 201.
			var err error
			t2, err = f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "Sales line", TemplateID: GenericTemplate, Transport: "udp", Enabled: true,
				Settings: GenericSettings{Mode: "address", Host: "192.0.2.20", CallerIDMode: "from", NumberFormat: "national"}}, "")
			if err != nil {
				return err
			}
			if err := f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, TrunkID: idText(t2)}); err != nil {
				return err
			}
			x, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "301", DepartmentID: f.sales, Name: "Sales desk", Enabled: true})
			if err != nil {
				return err
			}
			if salesDev, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			// A TLS phone while the server offers no TLS runs on UDP
			// (#2573).
			if _, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Secure", Kind: DeviceDeskPhone, Transport: "tls", Enabled: true}); err != nil {
				return err
			}
			return setConfig(f.ctx, tx, KeyFallbackExtension, idText(ext), time.Now())
		})
		cfg := astconf.Defaults()
		cfg.System.ARIPassword = "test-only-ari-password"
		cfg.Modules = pbx.Modules()
		m := pbx.Model{Asterisk: cfg}
		if err := f.s.Part().Fill(context.Background(), &m); err != nil {
			t.Fatal(err)
		}
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		devices := string(files[astconf.FilePJSIPDevices])
		trunks := string(files[astconf.FilePJSIPTrunks])
		dialplan := string(files[astconf.FileExtensions])
		for _, want := range []string{"[dev-" + idText(dev1) + "]", "webrtc = yes"} {
			if !strings.Contains(devices, want) {
				t.Errorf("pjsip_devices.conf lacks %q", want)
			}
		}
		// Every trunk that is on is in every route, in the engine's order,
		// with the caller ID in each trunk's format (the Sales line wants
		// the national form).
		trk, trk2 := "trk-"+idText(trunk), "trk-"+idText(t2)
		routes := map[string]string{}
		for _, d := range m.Asterisk.Devices {
			var hops []string
			for _, h := range d.EmergencyRoute {
				hops = append(hops, "trk-"+h.TrunkID+"/"+h.CallerID)
			}
			routes[d.ID] = strings.Join(hops, " ")
		}
		var server []string
		for _, h := range m.Asterisk.Emergency.Route {
			server = append(server, "trk-"+h.TrunkID+"/"+h.CallerID)
		}
		if got, want := strings.Join(server, " "), trk+"/+493023125000 "+trk2+"/03023125000"; got != want {
			t.Errorf("server route %q, want %q", got, want)
		}
		// The desk phone has its own caller ID on every trunk.
		if got, want := routes[idText(dev1)], trk+"/+493023125077 "+trk2+"/03023125077"; got != want {
			t.Errorf("desk phone route %q, want %q", got, want)
		}
		// The Sales device takes its department's trunk first, then the
		// server's, with the server's caller ID.
		if got, want := routes[idText(salesDev)], trk2+"/03023125000 "+trk+"/+493023125000"; got != want {
			t.Errorf("sales route %q, want %q", got, want)
		}
		if !strings.Contains(devices, "NPBX_EMERGENCY_TRUNK_1="+trk2) {
			t.Errorf("the Sales device's route is not in its endpoint:\n%s", devices)
		}
		if !strings.Contains(trunks, "[trk-"+idText(trunk)+"]") || !strings.Contains(trunks, "send_pai = yes") {
			t.Errorf("pjsip_trunks.conf:\n%s", trunks)
		}
		for _, want := range []string{"exten => 201,hint,", "exten => 0112,1,Goto(neopbx-failsafe-emergency,112,1)",
			"Set(NPBX_EMERGENCY_TRUNK_1=" + trk + ")", " same => n(ring),Set(_", " same => n,Dial(PJSIP/dev-"} {
			if !strings.Contains(dialplan, want) {
				t.Errorf("extensions.conf lacks %q", want)
			}
		}
		if strings.Contains(devices, "transport-tls") {
			t.Error("a TLS device went into the configuration without TLS")
		}
		if len(m.Extensions) != 2 || len(m.Devices) != 4 || len(m.Asterisk.Devices) != 4 {
			t.Errorf("model extensions %d devices %d", len(m.Extensions), len(m.Devices))
		}
	})
}

// A department with its own emergency trunk on a server without one still
// gets a failsafe route, and so does every other device (#238).
func TestPartRoutesEmergencyCallsWithoutAServerTrunk(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		b := f.genericTrunk("Carrier B")
		main := f.extension("201", f.main)
		sales := f.extension("301", f.sales)
		var mainDev, salesDev int64
		f.tx(func(tx *store.Tx) error {
			var err error
			if mainDev, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: main, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			if salesDev, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: sales, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, TrunkID: idText(b), CallerID: "+493023125300"})
		})
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Fatal(err)
		}
		trunkIDs := func(route []astconf.EmergencyHop) string {
			var ids []string
			for _, h := range route {
				ids = append(ids, h.TrunkID)
			}
			return strings.Join(ids, ",")
		}
		// Without a server trunk every trunk that is on, in id order.
		if got := trunkIDs(m.Asterisk.Emergency.Route); got != idText(a)+","+idText(b) {
			t.Errorf("server route %s", got)
		}
		for _, d := range m.Asterisk.Devices {
			switch d.ID {
			case idText(mainDev):
				if len(d.EmergencyRoute) != 0 {
					t.Errorf("the main device has a route of its own: %+v", d.EmergencyRoute)
				}
			case idText(salesDev):
				if got := trunkIDs(d.EmergencyRoute); got != idText(b)+","+idText(a) || d.EmergencyRoute[0].CallerID != "+493023125300" {
					t.Errorf("sales route %+v", d.EmergencyRoute)
				}
			}
		}
	})
}

// With no emergency trunk chosen, a trunk that cannot carry the emergency
// caller ID (from_user with the caller ID in From only)
// keeps Asterisk's configuration valid and is tried after the trunks that
// can carry it, in the failsafe and in the engine (decision P42).
func TestEmergencyRoutesTryTrunksThatHideTheCallerIDLast(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ppi := func(name string) int64 {
			var id int64
			f.tx(func(tx *store.Tx) error {
				var err error
				id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
					Name: name, TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
					MainNumber: "+493023125000",
					Settings:   GenericSettings{Mode: "address", Host: "192.0.2.20", Port: 5060, FromUser: "3023125", CallerIDMode: "from"},
				}, "")
				return err
			})
			return id
		}
		hidden := ppi("From line")
		x := f.extension("201", f.main)
		var dev int64
		f.tx(func(tx *store.Tx) error {
			var err error
			dev, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		fill := func() pbx.Model {
			t.Helper()
			m := pbx.Model{Asterisk: astconf.Defaults()}
			m.Asterisk.System.ARIPassword = "test-only-ari-password"
			m.Asterisk.Modules = pbx.Modules()
			if err := f.s.Part().Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			if _, err := astconf.Render(m.Asterisk); err != nil {
				t.Fatalf("the configuration is refused: %v", err)
			}
			return m
		}
		ids := func(route []astconf.EmergencyHop) string {
			var out []string
			for _, h := range route {
				out = append(out, h.TrunkID)
			}
			return strings.Join(out, ",")
		}
		decide := func() string {
			t.Helper()
			view, err := f.s.Directory().Fresh(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			r, err := view.Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			u, err := view.Extension(f.ctx, idText(x))
			if err != nil {
				t.Fatal(err)
			}
			d, err := engine.Decide(f.ctx, view, r, u, engine.Device{ID: idText(dev), ExtensionID: idText(x)}, "112", false)
			if err != nil || d.Kind != engine.DecideEmergency {
				t.Fatalf("decide %+v %v", d, err)
			}
			var out []string
			for _, c := range d.Trunks {
				out = append(out, c.TrunkID)
			}
			return strings.Join(out, ",")
		}

		// The PPI trunk alone: the failsafe dials it.
		m := fill()
		if got := ids(m.Asterisk.Emergency.Route); got != idText(hidden) {
			t.Fatalf("route with only the PPI trunk: %q", got)
		}
		if got := astconf.FirstHopWithoutCallerID(m.Asterisk.Emergency.Route, m.Asterisk.Trunks); got != idText(hidden) {
			t.Errorf("the first trunk is not reported as hiding the caller ID: %q", got)
		}
		if got := decide(); got != idText(hidden) {
			t.Errorf("engine order with only the PPI trunk: %q", got)
		}

		// A trunk that carries the caller ID comes first, though its id
		// sorts after the PPI trunk's.
		carrying := f.genericTrunk("PAI line")
		f.s.Changed()
		m = fill()
		want := idText(carrying) + "," + idText(hidden)
		if got := ids(m.Asterisk.Emergency.Route); got != want {
			t.Errorf("failsafe route %q, want %q", got, want)
		}
		if got := astconf.FirstHopWithoutCallerID(m.Asterisk.Emergency.Route, m.Asterisk.Trunks); got != "" {
			t.Errorf("a route led by a PAI trunk warns about %q", got)
		}
		if got := decide(); got != want {
			t.Errorf("engine order %q, want %q", got, want)
		}

		// With its outgoing calls off the carrying line is a last resort:
		// it comes after the PPI line with outgoing calls on, with the
		// engine up and in the failsafe alike (#1997).
		f.tx(func(tx *store.Tx) error {
			tr, err := GetTrunk(f.ctx, tx, carrying)
			if err != nil {
				return err
			}
			tr.Outbound = false
			return f.s.UpdateTrunk(f.ctx, tx, tr, nil)
		})
		f.s.Changed()
		want = idText(hidden) + "," + idText(carrying)
		if got := ids(fill().Asterisk.Emergency.Route); got != want {
			t.Errorf("failsafe route with the PAI line's outgoing calls off %q, want %q", got, want)
		}
		if got := decide(); got != want {
			t.Errorf("engine order with the PAI line's outgoing calls off %q, want %q", got, want)
		}

		// A trunk switched off is left out before the order is made.
		f.tx(func(tx *store.Tx) error {
			tr, err := GetTrunk(f.ctx, tx, carrying)
			if err != nil {
				return err
			}
			tr.Enabled = false
			return f.s.UpdateTrunk(f.ctx, tx, tr, nil)
		})
		f.s.Changed()
		if got := ids(fill().Asterisk.Emergency.Route); got != idText(hidden) {
			t.Errorf("route with the PAI trunk off: %q", got)
		}

		// The From trunk cannot be chosen as the emergency trunk, and the
		// configuration stays valid (#921).
		if err := f.try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(hidden), "+493023125000")
		}); !errors.Is(err, ErrEmergencyLineHidesCallerID) {
			t.Errorf("a From trunk chosen as the emergency trunk: %v", err)
		}
		f.s.Changed()
		m = pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Errorf("the configuration: %v", err)
		}
	})
}

func TestJournalWritesInBatchesAndKeepsTheNewestVersion(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		j := NewJournal(db)
		start := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
		rec := engine.CallRecord{ID: "c1", Direction: engine.DirectionInbound, DepartmentID: idText(f.sales), TrunkID: "7",
			DID: "+493023125001", CallerIDReceived: "04066969123", StartedAt: start,
			From: engine.Party{Number: "+494066969123", TrunkID: "7"}, To: engine.Party{ExtensionID: "3", Extension: "301", Number: "+493023125001"},
			Legs: []engine.LegRecord{{Channel: "x1", Role: engine.RoleCaller, TrunkID: "7", Number: "+494066969123", StartedAt: start}}}
		_ = j.Save(f.ctx, rec)
		rec.AnsweredAt = start.Add(1500 * time.Millisecond)
		rec.EndedAt = start.Add(61500 * time.Millisecond)
		rec.Outcome, rec.EndedBy, rec.Cause = engine.OutcomeAnswered, engine.EndedByCaller, asterisk.CauseNormal
		rec.AnsweredBy = &engine.Party{ExtensionID: "3", DeviceID: "9"}
		rec.Legs = append(rec.Legs, engine.LegRecord{Channel: "c1-1", Role: engine.RoleCallee, ExtensionID: "3", DeviceID: "9",
			StartedAt: start, AnsweredAt: rec.AnsweredAt, EndedAt: rec.EndedAt, Result: engine.LegAnswered})
		rec.Segments = []engine.Segment{{Kind: "talk", ExtensionID: "3", DeviceID: "9", StartedAt: rec.AnsweredAt, EndedAt: rec.EndedAt, Result: "answered"}}
		_ = j.Save(f.ctx, rec)
		_ = j.Save(f.ctx, engine.CallRecord{ID: "c2", Direction: engine.DirectionInternal, DepartmentID: idText(f.main), StartedAt: start.Add(time.Hour)})
		if err := j.Flush(f.ctx); err != nil {
			t.Fatal(err)
		}
		c, found, err := GetCall(f.ctx, db, "c1")
		if err != nil || !found || c.Outcome != "answered" || c.TalkMS != 60000 || c.RingMS != 1500 || len(c.Legs) != 2 ||
			len(c.Segments) != 1 || c.Segments[0].DurationMS != 60000 || c.AnsweredDeviceID != "9" || c.CallerIDReceived != "04066969123" {
			t.Fatalf("c1: %+v %v %v", c, found, err)
		}
		if got := c.AnsweredAt.UTC().Format(time.RFC3339Nano); got != "2026-11-02T09:00:01.5Z" {
			t.Errorf("answered at %s", got)
		}
		// Scoped: Sales sees c1, Main sees c2, and an extension sees its
		// own call without the permission.
		list, total, _ := ListCalls(f.ctx, db, access.Scope{IDs: []int64{f.sales}}, CallFilter{}, 10, 0)
		if total != 1 || list[0].ID != "c1" {
			t.Fatalf("sales sees %+v", list)
		}
		list, total, _ = ListCalls(f.ctx, db, access.Scope{}, CallFilter{Own: Own{Held: []Held{{ExtensionID: 3}}}}, 10, 0)
		if total != 1 || list[0].ID != "c1" {
			t.Fatalf("extension 3 sees %+v", list)
		}
		list, total, _ = ListCalls(f.ctx, db, access.Scope{All: true}, CallFilter{Direction: "internal"}, 10, 0)
		if total != 1 || list[0].ID != "c2" {
			t.Fatalf("internal calls %+v", list)
		}
		list, _, _ = ListCalls(f.ctx, db, access.Scope{All: true}, CallFilter{}, 10, 0)
		if len(list) != 2 || list[0].ID != "c2" {
			t.Fatalf("newest first: %+v", list)
		}
		// The housekeeping rule deletes old calls with their legs, and
		// nothing while its setting cannot be read: the default may be
		// shorter than what was set (#2756).
		hk := housekeeping.NewAt(db, func() time.Time { return start.AddDate(3, 0, 0) })
		hk.Add(JournalRule(db))
		if err := store.PutConfig(f.ctx, db, KeyRetentionDays, "ten years", start); err != nil {
			t.Fatal(err)
		}
		if _, err := hk.RunOnce(f.ctx); err != nil {
			t.Fatal(err)
		}
		if _, n, _ := ListCalls(f.ctx, db, access.Scope{All: true}, CallFilter{}, 10, 0); n != 2 {
			t.Fatalf("%d calls left though the retention could not be read", n)
		}
		gone, cancel := context.WithCancel(f.ctx)
		cancel()
		if _, err := Retention(gone, db); err == nil {
			t.Error("a database that does not answer is no error")
		}
		if err := store.PutConfig(f.ctx, db, KeyRetentionDays, "1", start); err != nil {
			t.Fatal(err)
		}
		if _, err := hk.RunOnce(f.ctx); err != nil {
			t.Fatal(err)
		}
		if _, n, _ := ListCalls(f.ctx, db, access.Scope{All: true}, CallFilter{}, 10, 0); n != 0 {
			t.Fatalf("%d calls left after the retention", n)
		}
		if n, _ := count(f.ctx, db, `SELECT COUNT(*) FROM call_legs`); n != 0 {
			t.Fatalf("%d legs left", n)
		}
	})
}

// In multi-company mode the failsafe's emergency routes follow the
// engine's order: a device tries its company's trunks before the other
// companies', and a device of a company without trunks of its own takes
// the server's route, which ends on the other companies' trunks (decision
// P71, #884).
func TestFailsafeEmergencyRoutesTryTheCompanysOwnTrunksFirst(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		b := f.genericTrunk("Carrier B")
		c := f.genericTrunk("Carrier C")
		mainX := f.extension("201", f.main)
		salesX := f.extension("301", f.sales)
		var other int64
		devs := map[string]int64{}
		f.tx(func(tx *store.Tx) error {
			var err error
			if other, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Other", NumberRangeStart: "700", NumberRangeEnd: "799"}); err != nil {
				return err
			}
			if err := access.SetMultiCompany(f.ctx, tx, true); err != nil {
				return err
			}
			// A is Sales', B the main company's, C nobody's.
			if err := f.s.SetTrunkDepartments(f.ctx, tx, a, []TrunkDepartment{{DepartmentID: f.sales}}); err != nil {
				return err
			}
			return f.s.SetTrunkDepartments(f.ctx, tx, b, []TrunkDepartment{{DepartmentID: f.main}})
		})
		otherX := f.extension("701", other)
		f.tx(func(tx *store.Tx) error {
			for name, x := range map[string]int64{"main": mainX, "sales": salesX, "other": otherX} {
				id, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
				if err != nil {
					return err
				}
				devs[name] = id
			}
			return nil
		})
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Fatal(err)
		}
		view, err := f.s.Directory().Fresh(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, err := view.Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		trunkIDs := func(route []astconf.EmergencyHop) string {
			var ids []string
			for _, h := range route {
				ids = append(ids, h.TrunkID)
			}
			return strings.Join(ids, ",")
		}
		A, B, C := idText(a), idText(b), idText(c)
		server := trunkIDs(m.Asterisk.Emergency.Route)
		if server != C+","+A+","+B || server != strings.Join(r.EmergencyOrder(""), ",") {
			t.Errorf("server route %s, engine %v", server, r.EmergencyOrder(""))
		}
		want := map[string]string{"main": B + "," + C + "," + A, "sales": A + "," + C + "," + B, "other": ""}
		dept := map[string]int64{"main": f.main, "sales": f.sales, "other": other}
		for _, d := range m.Asterisk.Devices {
			for name, id := range devs {
				if d.ID != idText(id) {
					continue
				}
				if got := trunkIDs(d.EmergencyRoute); got != want[name] {
					t.Errorf("%s device route %q, want %q", name, got, want[name])
				}
				if engine := strings.Join(r.EmergencyOrder(idText(dept[name])), ","); want[name] != "" && engine != want[name] {
					t.Errorf("%s: the engine tries %s", name, engine)
				}
			}
		}
	})
}

// Where the phone is decides (P156a): with the main department's site in
// Austria and its own Austrian line, the failsafe reads the emergency
// numbers of Germany and Austria for every device. The Vienna phone, a
// phone of the main department at no site, and a phone at the Vienna site
// whose extension moved to Sales all try the Austrian line first and never
// show the server's emergency caller ID (the head office's address); a
// phone of Sales at no site keeps the server's route and number. A phone
// of the main department at the head office's site of no department
// dials as the head office does (P156b).
func TestTheFailsafeKnowsASitesCountryAndNeverShowsTheServersNumberForIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		b := f.genericTrunk("Carrier AT")
		x := f.extension("201", f.main)
		y := f.extension("202", f.main)
		z := f.extension("301", f.sales)
		w := f.extension("302", f.sales)
		devs := map[string]int64{}
		f.tx(func(tx *store.Tx) error {
			for name, ext := range map[string]int64{"vienna": x, "office": y, "moved": z, "sales": w, "berlin": x} {
				id, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
				if err != nil {
					return err
				}
				devs[name] = id
			}
			if err := f.s.SetServerEmergency(f.ctx, tx, "DE", "", idText(a), "+493023125000"); err != nil {
				return err
			}
			if err := f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.main, TrunkID: idText(b)}); err != nil {
				return err
			}
			now := store.TimeValue(time.Now())
			site, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, created_at, updated_at) VALUES ('Vienna', ?, 'AT', ?, ?)`,
				f.main, now, now)
			if err != nil {
				return err
			}
			for _, d := range []string{"vienna", "moved"} {
				if _, err := tx.Exec(f.ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, devs[d], site); err != nil {
					return err
				}
			}
			// The head office's gateway: a site of no department and no
			// country of its own, with a phone of the main department.
			berlin, err := tx.Insert(f.ctx, `INSERT INTO sites (name, country, created_at, updated_at) VALUES ('Berlin', '', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, devs["berlin"], berlin)
			return err
		})
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Fatal(err)
		}
		if got := m.Asterisk.Emergency.Countries; !slices.Equal(got, []string{"DE", "AT"}) {
			t.Fatalf("the failsafe reads the emergency numbers of %v", got)
		}
		routes := map[string][]astconf.EmergencyHop{}
		countries := map[string]string{}
		for _, d := range m.Asterisk.Devices {
			routes[d.ID] = d.EmergencyRoute
			countries[d.ID] = d.EmergencyCountry
		}
		// Each device names the country the failsafe reads first (P156a)
		for name, want := range map[string]string{"vienna": "AT", "office": "AT", "moved": "AT", "sales": "DE", "berlin": "DE"} {
			if got := countries[idText(devs[name])]; got != want {
				t.Fatalf("%s reads %q first, want %s", name, got, want)
			}
		}
		for _, name := range []string{"vienna", "office", "moved"} {
			route := routes[idText(devs[name])]
			if len(route) == 0 || route[0].TrunkID != idText(b) {
				t.Fatalf("%s's route %+v", name, route)
			}
			for _, h := range route {
				if h.CallerID == "+493023125000" {
					t.Fatalf("%s's route shows the server's number: %+v", name, route)
				}
			}
		}
		if r := routes[idText(devs["sales"])]; len(r) != 0 {
			t.Fatalf("the Sales phone has a route of its own: %+v", r)
		}
		// Where the phone is decides for every site (P156b): the main
		// department's phone at Berlin takes the server's route and
		// number, not the Austrian line.
		if r := routes[idText(devs["berlin"])]; len(r) != 0 {
			t.Fatalf("the Berlin phone of the main department has a route of its own: %+v", r)
		}
		view, err := f.s.Directory().Fresh(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, err := view.Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if r.DepartmentCountry[idText(f.main)] != "AT" || r.DepartmentCountry[idText(f.sales)] != "" {
			t.Fatalf("department countries %v", r.DepartmentCountry)
		}
		for name, want := range map[string]engine.Device{
			"berlin": {AtSite: true},
			"vienna": {AtSite: true, Country: "AT", EmergencyDepartment: idText(f.main)},
			"office": {Country: "AT", EmergencyDepartment: idText(f.main)},
			"sales":  {},
		} {
			got, err := view.DeviceByResource(f.ctx, engine.EndpointPrefix+idText(devs[name]))
			if err != nil {
				t.Fatal(err)
			}
			if got.AtSite != want.AtSite || got.Country != want.Country || got.EmergencyDepartment != want.EmergencyDepartment {
				t.Errorf("%s: at site %v, country %q, department %q; want %v, %q, %q", name, got.AtSite, got.Country,
					got.EmergencyDepartment, want.AtSite, want.Country, want.EmergencyDepartment)
			}
		}
	})
}

// A call flow's tags are segments of kind "tag": the tag filter finds the
// call by the whole tag without case, the search by a part of it, and
// another tag or a call without one does not match (#955).
func TestTheCallLogFindsCallsByTheirTags(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		j := NewJournal(db)
		start := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
		tagged := engine.CallRecord{ID: "t1", Direction: engine.DirectionInbound, DepartmentID: idText(f.main), StartedAt: start,
			From: engine.Party{Number: "+494066969123"},
			Segments: []engine.Segment{{Kind: "call_flow", StartedAt: start, Target: engine.Ref{Kind: "call_flow", ID: "4"}},
				{Kind: "tag", StartedAt: start, EndedAt: start, Target: engine.Ref{Kind: "call_flow", ID: "4"}, Detail: "Order line"}}}
		_ = j.Save(f.ctx, tagged)
		_ = j.Save(f.ctx, engine.CallRecord{ID: "t2", Direction: engine.DirectionInbound, DepartmentID: idText(f.main), StartedAt: start,
			From:     engine.Party{Number: "+494066969124"},
			Segments: []engine.Segment{{Kind: "tag", StartedAt: start, EndedAt: start, Detail: "Complaint"}}})
		_ = j.Save(f.ctx, engine.CallRecord{ID: "t3", Direction: engine.DirectionInbound, DepartmentID: idText(f.main), StartedAt: start,
			From: engine.Party{Number: "+494066969125", Name: "Order person"}})
		if err := j.Flush(f.ctx); err != nil {
			t.Fatal(err)
		}
		ids := func(fl CallFilter) []string {
			t.Helper()
			list, _, err := ListCalls(f.ctx, db, access.Scope{All: true}, fl, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, c := range list {
				out = append(out, c.ID)
			}
			slices.Sort(out)
			return out
		}
		for _, tc := range []struct {
			f    CallFilter
			want []string
		}{
			{CallFilter{Tag: "order line"}, []string{"t1"}},
			{CallFilter{Tag: " Complaint "}, []string{"t2"}},
			{CallFilter{Tag: "order"}, nil},
			{CallFilter{Query: "der li"}, []string{"t1"}},
			{CallFilter{Query: "order"}, []string{"t1", "t3"}},
		} {
			if got := ids(tc.f); !slices.Equal(got, tc.want) {
				t.Errorf("%+v: calls %v, want %v", tc.f, got, tc.want)
			}
		}
	})
}

// TestTheEngineKnowsTheUsersALineSignsInWith (#1344): the user names of a
// registration go to the engine's trunk, so To naming one of them on a
// call to the registered contact is no called number. So do the addresses
// its provider's calls come from (#2708).
func TestTheEngineKnowsTheUsersALineSignsInWith(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var id int64
		f.tx(func(tx *store.Tx) error {
			var err error
			id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
				Name: "Registered", TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true,
				Settings: GenericSettings{Mode: "register", Host: "192.0.2.10", Port: 5060, Username: "150", AuthUsername: "fernhill-auth",
					OutboundProxy: "proxy.example.net", Match: []string{"192.0.2.64/28"}},
			}, "test-only-password")
			return err
		})
		r, err := f.s.Directory().Routing(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Trunks[idText(id)].Servers; !slices.Equal(got, []string{"192.0.2.10", "proxy.example.net", "192.0.2.64/28"}) {
			t.Errorf("the provider's servers %v", got)
		}
		got := r.Trunks[idText(id)].AccountUsers
		if !slices.Contains(got, "150") || !slices.Contains(got, "fernhill-auth") {
			t.Fatalf("account users %v", got)
		}
		for _, u := range got {
			if u == "" {
				t.Fatalf("an empty account user: %v", got)
			}
		}
	})
}

// The failsafe reads emergency numbers after the outside lines the
// outbound rules take off (P152): the rule for everyone that takes a 9 off
// and Sales' rule that takes two digits off both reach Asterisk's
// configuration, in the rules' order, as steps of the one context of
// outside lines; with the server down nothing knows a caller's company
// (P153a).
func TestTheFailsafeKnowsTheOutsideLinesOfTheRules(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		f.extension("201", f.main)
		desk := f.extension("302", f.sales)
		f.tx(func(tx *store.Tx) error {
			if _, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: desk, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			if _, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Outside line 9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{idText(a)}}); err != nil {
				return err
			}
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Sales carrier code", DepartmentID: &f.sales, MinLength: 12, StripDigits: 2, TrunkIDs: []string{idText(a)}})
			return err
		})
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(m.Asterisk.Emergency.OutsideLines, []numbering.OutsideLine{{Prefix: "9"}, {Digits: 2}}) {
			t.Fatalf("outside lines %+v", m.Asterisk.Emergency.OutsideLines)
		}
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatal(err)
		}
		conf := string(files[astconf.FileExtensions])
		if !strings.Contains(conf, "["+astconf.FailsafeLinesContext+"]") || !strings.Contains(conf, `"${EXTEN:0:1}" = "9"`) ||
			!strings.Contains(conf, "${LEN(${FILTER(0123456789,${EXTEN:0:2})})} = 2") {
			t.Errorf("the failsafe lacks the lines:\n%s", conf)
		}
	})
}

// The inbound failsafe applies the server's blocks of inbound callers, in
// the form they were written and in E.164, and none of a department's: it
// does not know the DID's department.
func TestTheInboundFailsafeGetsTheServersInboundBlocks(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ext, _, _ := seedCalling(f)
		var noPlus int64
		f.tx(func(tx *store.Tx) error {
			var err error
			noPlus, err = f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "No plus", TemplateID: GenericTemplate, Transport: "udp", Enabled: true,
				Settings: GenericSettings{Mode: "address", Host: "192.0.2.21", CallerIDMode: "from", NumberFormat: "e164_no_plus"}}, "")
			if err != nil {
				return err
			}
			if _, err := f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "Off", TemplateID: GenericTemplate, Transport: "udp", Enabled: false,
				Settings: GenericSettings{Mode: "address", Host: "192.0.2.22", CallerIDMode: "from", NumberFormat: "e164_no_plus"}}, ""); err != nil {
				return err
			}
			for _, b := range []BlockedNumber{
				{Pattern: "03023125150", Direction: BlockInbound},
				// Longer than E.164 once written in E.164: no form can match,
				// and the configuration stays valid (#1976)
				{Pattern: "011111111111111*", Direction: BlockInbound},
				{Pattern: "+493023125170", Direction: BlockOutbound},
				{Pattern: "anonymous", Direction: BlockInbound},
				{Pattern: "*999", Direction: BlockBoth},
				{Pattern: "+4930231258*", Direction: BlockOutbound},
				{Pattern: "+4930231257*", Direction: BlockBoth, DepartmentID: &f.sales},
				{Pattern: "0302312560", Direction: BlockInbound, DepartmentID: &f.main},
			} {
				if _, err := f.s.CreateBlockedNumber(f.ctx, tx, b); err != nil {
					return err
				}
			}
			return setConfig(f.ctx, tx, KeyFallbackExtension, idText(ext), time.Now())
		})
		cfg := astconf.Defaults()
		cfg.System.ARIPassword = "test-only-ari-password"
		cfg.Modules = pbx.Modules()
		m := pbx.Model{Asterisk: cfg}
		if err := f.s.Part().Fill(context.Background(), &m); err != nil {
			t.Fatal(err)
		}
		bl := m.Asterisk.InboundFallback.Blocks
		want := []string{"+4930231259*", "+493023125150", "anonymous", "*999"}
		got := slices.Clone(bl.Patterns)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("patterns %q, want %q", bl.Patterns, want)
		}
		if bl.CountryCode != "49" || bl.NationalPrefix != "0" || bl.InternationalPrefix != "00" || bl.NationalWithoutPrefix != 0 {
			t.Errorf("plan %+v", bl)
		}
		if !slices.Equal(bl.TrunksWithoutPlus, []string{idText(noPlus)}) {
			t.Errorf("trunks without the plus %q, want %q", bl.TrunksWithoutPlus, idText(noPlus))
		}
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		dialplan := string(files["extensions.conf"])
		for _, want := range []string{"^[+]4930231259", "^[+]493023125150$", "999$", `"${CHANNEL(endpoint)}" = "trk-` + idText(noPlus) + `"`} {
			if !strings.Contains(dialplan, want) {
				t.Errorf("extensions.conf lacks %q", want)
			}
		}
		for _, not := range []string{"4930231258", "4930231257", "302312560", "493023125170", "11111111111111", "^03023125150"} {
			if strings.Contains(dialplan, not) {
				t.Errorf("extensions.conf has %q, a block the failsafe must not apply", not)
			}
		}
	})
}

// A web device may carry video while its department allows video calls
// between colleagues (on by default, #396): the engine knows it, and its
// endpoint offers VP8 and H.264 after its audio codecs. A desk phone never
// does, and switching the department off takes video from its web devices.
func TestWebDevicesCarryVideoWhileTheirDepartmentAllowsIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x := f.extension("201", f.main)
		var web, desk int64
		f.tx(func(tx *store.Tx) error {
			var err error
			if web, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Browser", Kind: DeviceWeb, Transport: "ws", Enabled: true}); err != nil {
				return err
			}
			desk, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		check := func(step string, want bool) {
			t.Helper()
			view, err := f.s.Directory().Fresh(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			devs, err := view.Devices(f.ctx, idText(x))
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range devs {
				if got := d.Video; got != (want && d.ID == idText(web)) {
					t.Errorf("%s: device %s video %v", step, d.Name, got)
				}
			}
			m := pbx.Model{Asterisk: astconf.Defaults()}
			m.Asterisk.System.ARIPassword = "test-only-ari-password"
			m.Asterisk.Modules = pbx.Modules()
			if err := f.s.Part().Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			files, err := astconf.Render(m.Asterisk)
			if err != nil {
				t.Fatalf("%s: the configuration is refused: %v", step, err)
			}
			devices := string(files["pjsip_devices.conf"])
			webAllow := "[dev-" + idText(web) + "]"
			i := strings.Index(devices, webAllow)
			j := strings.Index(devices, "[dev-"+idText(desk)+"]")
			if i < 0 || j < 0 {
				t.Fatalf("%s: endpoints missing from pjsip_devices.conf", step)
			}
			section := devices[i:]
			if k := strings.Index(section[1:], "\n["); k > 0 {
				section = section[:k+1]
			}
			if got := strings.Contains(section, "vp8,h264"); got != want {
				t.Errorf("%s: the web endpoint offers video %v:\n%s", step, got, section)
			}
			if strings.Contains(devices[j:j+400], "vp8") {
				t.Errorf("%s: the desk phone offers video", step)
			}
		}
		check("on by default", true)
		f.tx(func(tx *store.Tx) error {
			d, _, err := access.GetDepartmentForUpdate(f.ctx, tx, f.main)
			if err != nil {
				return err
			}
			off := false
			d.VideoCalls = &off
			return access.UpdateDepartment(f.ctx, tx, d)
		})
		f.s.Changed()
		check("switched off", false)
	})
}

// The failsafe's emergency route keeps every line the engine's order has,
// also on a server with far more lines than the old cap of 16: a line
// with outgoing calls off whose id sorts first comes last and stays in.
// A line with outgoing calls off that cannot carry the caller ID (group 5)
// comes after it, and a line with outgoing calls off that is the only
// line is the route (#1997).
func TestTheFailsafeKeepsEveryLineOfTheEmergencyOrder(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		line := func(i int, outbound, carries bool) int64 {
			t.Helper()
			mode := "pai"
			from := ""
			if !carries {
				mode, from = "from", "3023125"
			}
			var id int64
			if err := f.try(func(tx *store.Tx) error {
				var err error
				id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
					Name: "Line " + strconv.Itoa(i), TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true,
					Outbound: outbound, MainNumber: "+493023125000",
					Settings: GenericSettings{Mode: "address", Host: "192.0.2." + strconv.Itoa(10+i), Port: 5060, FromUser: from, CallerIDMode: mode},
				}, "")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return id
		}
		fill := func() []astconf.EmergencyHop {
			t.Helper()
			f.s.Changed()
			m := pbx.Model{Asterisk: astconf.Defaults()}
			m.Asterisk.System.ARIPassword = "test-only-ari-password"
			m.Asterisk.Modules = pbx.Modules()
			if err := f.s.Part().Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			if _, err := astconf.Render(m.Asterisk); err != nil {
				t.Fatalf("the configuration is refused: %v", err)
			}
			return m.Asterisk.Emergency.Route
		}

		only := line(0, false, true)
		if route := fill(); len(route) != 1 || route[0].TrunkID != idText(only) {
			t.Fatalf("the only line, with outgoing calls off: route %+v", route)
		}
		last := line(1, false, false)
		var on []string
		for i := 2; i <= 40; i++ {
			on = append(on, idText(line(i, true, true)))
		}
		route := fill()
		var got []string
		for _, h := range route {
			got = append(got, h.TrunkID)
		}
		// The engine takes the lines by id as text, as it sorts its map
		sort.Strings(on)
		want := append(on, idText(only), idText(last))
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("failsafe route %v, want the 39 lines with outgoing calls on, then %d, then %d (cannot carry the caller ID)",
				got, only, last)
		}
	})
}

// A site's own emergency caller ID (#1859): a phone of the main
// department at the Hamburg site shows it in the failsafe and with the
// engine up; the extension's own number still comes first; a phone at
// no site shows the server's.
func TestAPhoneAtASiteShowsTheSitesEmergencyCallerID(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		// Austria's line takes numbers as Austria dials them at home (#2525).
		var at int64
		f.tx(func(tx *store.Tx) error {
			var err error
			at, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
				Name: "Carrier AT", TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
				Settings: GenericSettings{Mode: "address", Host: "192.0.2.11", Port: 5060, CallerIDMode: "pai", NumberFormat: "national"},
			}, "")
			return err
		})
		x := f.extension("201", f.main)
		y := f.extension("202", f.main)
		v := f.extension("301", f.sales)
		devs := map[string]int64{}
		const site = "+494066969900"
		const vienna = "+43103125900"
		if err := f.try(func(tx *store.Tx) error {
			for name, ext := range map[string]int64{"hamburg": x, "office": x, "own": y, "vienna": v} {
				id, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
				if err != nil {
					return err
				}
				devs[name] = id
			}
			if _, err := tx.Exec(f.ctx, `UPDATE extensions SET emergency_caller_id = '+493023125202' WHERE id = ?`, y); err != nil {
				return err
			}
			if err := f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(a), "+493023125000"); err != nil {
				return err
			}
			// Sales calls from Austria over its own line, with a number of its own
			if err := f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, TrunkID: idText(at), CallerID: "+43103125000"}); err != nil {
				return err
			}
			now := store.TimeValue(time.Now())
			id, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, emergency_caller_id, created_at, updated_at)
				VALUES ('Hamburg', ?, '', ?, ?, ?)`, f.main, site, now, now)
			if err != nil {
				return err
			}
			for _, d := range []string{"hamburg", "own"} {
				if _, err := tx.Exec(f.ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, devs[d], id); err != nil {
					return err
				}
			}
			// A site in its own country with a number of its own
			vid, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, emergency_caller_id, created_at, updated_at)
				VALUES ('Vienna', ?, 'AT', ?, ?, ?)`, f.sales, vienna, now, now)
			if err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, devs["vienna"], vid)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.System.ARIPassword = "test-only-ari-password"
		m.Asterisk.Modules = pbx.Modules()
		if err := f.s.Part().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Fatal(err)
		}
		shows := func(name string) string {
			for _, d := range m.Asterisk.Devices {
				if d.ID == idText(devs[name]) {
					if len(d.EmergencyRoute) == 0 {
						return m.Asterisk.Emergency.Route[0].CallerID
					}
					return d.EmergencyRoute[0].CallerID
				}
			}
			return "?"
		}
		view, err := f.s.Directory().Fresh(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, err := view.Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		decided := func(name string, ext int64) string {
			u, err := view.Extension(f.ctx, idText(ext))
			if err != nil {
				t.Fatal(err)
			}
			dev, err := view.DeviceByResource(f.ctx, engine.EndpointPrefix+idText(devs[name]))
			if err != nil {
				t.Fatal(err)
			}
			d, err := engine.Decide(f.ctx, view, r, u, dev, "112", false)
			if err != nil || len(d.Trunks) == 0 {
				t.Fatalf("decide %+v %v", d, err)
			}
			return d.Trunks[0].CallerID
		}
		for name, c := range map[string]struct {
			ext  int64
			want string
		}{"hamburg": {x, site}, "own": {y, "+493023125202"}, "office": {x, "+493023125000"}, "vienna": {v, "0103125900"}} {
			if got := shows(name); got != c.want {
				t.Errorf("the failsafe shows %s for the %s phone, want %s", got, name, c.want)
			}
			if got := decided(name, c.ext); got != c.want {
				t.Errorf("the engine shows %s for the %s phone, want %s", got, name, c.want)
			}
		}
	})
}

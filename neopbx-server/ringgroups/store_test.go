package ringgroups

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

const testSecret = "test-only-server-secret-of-some-length"

type fixture struct {
	t     *testing.T
	db    *store.DB
	calls *calling.Store
	s     *Store
	ctx   context.Context
	main  int64
	sales int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: db, calls: calls, s: For(calls), ctx: ctx}
	if f.main, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		f.sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales"})
		return err
	})
	return f
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.db.InTx(f.ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) try(fn func(tx *store.Tx) error) error { return f.db.InTx(f.ctx, fn) }

func (f *fixture) extension(number string, dept int64) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: number, DepartmentID: dept, Name: "Ext " + number, Enabled: true})
		return err
	})
	return id
}

func (f *fixture) ringGroup(g RingGroup) (int64, error) {
	var id int64
	err := f.try(func(tx *store.Tx) error {
		var err error
		id, err = f.s.CreateRingGroup(f.ctx, tx, g)
		return err
	})
	f.calls.Changed()
	return id, err
}

func wantProblem(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		p, _ := calling.AsProblem(err)
		w, _ := calling.AsProblem(want)
		if p == nil || w == nil || p.Code != w.Code {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
}

func TestRingGroupsInTheStore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a, b, c := f.extension("201", f.main), f.extension("202", f.main), f.extension("301", f.sales)
		id, err := f.ringGroup(RingGroup{Number: "600", Name: "Support line", DepartmentID: f.main,
			Members: members(b, a, c), NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: idText(a)}})
		if err != nil {
			t.Fatal(err)
		}
		g, err := GetRingGroup(f.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if g.Strategy != StrategyRingAll || g.RingSeconds != DefaultRingSeconds {
			t.Errorf("defaults: %s %d", g.Strategy, g.RingSeconds)
		}
		if got := MemberIDs(g.Members); !slices.Equal(got, []int64{b, a, c}) || g.Members[0].Number != "202" {
			t.Errorf("members %v keep their order", g.Members)
		}
		// The number is taken in the number space and named there.
		e, taken, err := calling.Lookup(f.ctx, db, "600")
		if err != nil || !taken || e.Kind != KindRingGroup || e.Name != "Support line" {
			t.Fatalf("number space: %+v %v %v", e, taken, err)
		}
		_, err = f.ringGroup(RingGroup{Number: "600", Name: "Other", DepartmentID: f.main})
		wantProblem(t, err, calling.ErrNumberTaken)
		_, err = f.ringGroup(RingGroup{Number: "201", Name: "Other", DepartmentID: f.main})
		wantProblem(t, err, calling.ErrNumberTaken)
		_, err = f.ringGroup(RingGroup{Number: "601", Name: "Other", DepartmentID: f.main, Members: members(a, a)})
		wantProblem(t, err, ErrMembersInvalid)
		_, err = f.ringGroup(RingGroup{Number: "601", Name: "Other", DepartmentID: f.main, Strategy: "random"})
		wantProblem(t, err, ErrStrategyInvalid)
		_, err = f.ringGroup(RingGroup{Number: "601", Name: "Other", DepartmentID: f.main, RingSeconds: 2})
		wantProblem(t, err, ErrRingSecondsInvalid)

		// The directory resolves the number to the ring group.
		dest, err := f.calls.Directory().ResolveNumber(f.ctx, "600")
		if err != nil || dest.Kind != KindRingGroup || dest.ID != idText(id) {
			t.Fatalf("directory: %+v %v", dest, err)
		}
		// The engine's source sees it.
		src, ok, err := f.s.RingGroup(f.ctx, idText(id))
		if err != nil || !ok || len(src.Members) != 3 {
			t.Fatalf("source: %+v %v %v", src, ok, err)
		}

		// A DID may point at it.
		var trunk int64
		f.tx(func(tx *store.Tx) error {
			var err error
			trunk, err = f.calls.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "T", TemplateID: calling.GenericTemplate, Transport: "udp",
				Enabled: true, Inbound: true, Settings: calling.GenericSettings{Mode: "address", Host: "192.0.2.10", Port: 5060, CallerIDMode: "pai"}}, "")
			if err != nil {
				return err
			}
			_, err = f.calls.CreateDID(f.ctx, tx, calling.DID{Number: "+493023125001", TrunkID: trunk, DepartmentID: f.main,
				Destination: &calling.Destination{Kind: KindRingGroup, ID: idText(id)}})
			return err
		})

		// Moving the number moves the reservation.
		g.Number, g.Strategy, g.RingSeconds = "610", StrategyPrioritisedHunt, 15
		f.tx(func(tx *store.Tx) error { return f.s.UpdateRingGroup(f.ctx, tx, g) })
		if _, taken, _ := calling.Lookup(f.ctx, db, "600"); taken {
			t.Error("the old number is still taken")
		}
		f.calls.Changed()
		if src, _, _ := f.s.RingGroup(f.ctx, idText(id)); src.Number != "610" || src.Strategy != StrategyPrioritisedHunt {
			t.Errorf("the engine's source did not follow the change: %+v", src)
		}

		// An extension that goes leaves the group; the no-answer
		// destination it was goes too.
		f.tx(func(tx *store.Tx) error {
			_, err := f.calls.DeleteExtension(f.ctx, tx, a)
			return err
		})
		g, _ = GetRingGroup(f.ctx, db, id)
		if got := MemberIDs(g.Members); !slices.Equal(got, []int64{b, c}) {
			t.Errorf("members after the delete: %v", got)
		}
		if g.NoAnswer != nil {
			t.Errorf("the no-answer destination still names the deleted extension: %+v", g.NoAnswer)
		}

		// Deleting the group frees the number and clears the DID.
		f.tx(func(tx *store.Tx) error { return f.s.DeleteRingGroup(f.ctx, tx, id) })
		if _, taken, _ := calling.Lookup(f.ctx, db, "610"); taken {
			t.Error("the number is still taken after the delete")
		}
		var kind string
		if err := db.QueryRow(f.ctx, `SELECT destination_kind FROM dids WHERE number = ?`, "+493023125001").Scan(&kind); err != nil || kind != "" {
			t.Errorf("the DID still points at %q (%v)", kind, err)
		}
		f.tx(func(tx *store.Tx) error {
			wantProblem(t, f.s.DeleteRingGroup(f.ctx, tx, id), ErrRingGroupNotFound)
			return nil
		})
	})
}

func TestRingGroupsRefuseNoAnswerLoops(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a, err := f.ringGroup(RingGroup{Number: "600", Name: "A", DepartmentID: f.main})
		if err != nil {
			t.Fatal(err)
		}
		b, err := f.ringGroup(RingGroup{Number: "601", Name: "B", DepartmentID: f.main,
			NoAnswer: &calling.Destination{Kind: KindRingGroup, ID: idText(a)}})
		if err != nil {
			t.Fatal(err)
		}
		g, _ := GetRingGroup(f.ctx, db, a)
		g.NoAnswer = &calling.Destination{Kind: KindRingGroup, ID: idText(b)}
		wantProblem(t, f.try(func(tx *store.Tx) error { return f.s.UpdateRingGroup(f.ctx, tx, g) }), ErrDestinationLoop)
		g.NoAnswer = &calling.Destination{Kind: KindRingGroup, ID: idText(a)}
		wantProblem(t, f.try(func(tx *store.Tx) error { return f.s.UpdateRingGroup(f.ctx, tx, g) }), ErrDestinationLoop)
		g.NoAnswer = &calling.Destination{Kind: KindRingGroup, ID: "999999"}
		wantProblem(t, f.try(func(tx *store.Tx) error { return f.s.UpdateRingGroup(f.ctx, tx, g) }), calling.ErrDestinationInvalid)
	})
}

func TestMultiCompanyRingGroupsTakeMembersOfTheirOwnDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		own, other := f.extension("201", f.main), f.extension("301", f.sales)
		if _, err := f.ringGroup(RingGroup{Number: "600", Name: "Shared", DepartmentID: f.main, Members: members(own, other)}); err != nil {
			t.Fatalf("a single company shares extensions across departments: %v", err)
		}
		if err := db.SetConfig(f.ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		_, err := f.ringGroup(RingGroup{Number: "601", Name: "Company", DepartmentID: f.main, Members: members(own, other)})
		wantProblem(t, err, ErrMembersInvalid)
	})
}

func TestPagingGroupsInTheStore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a, b := f.extension("201", f.main), f.extension("202", f.main)
		var id int64
		f.tx(func(tx *store.Tx) error {
			var err error
			id, err = f.s.CreatePagingGroup(f.ctx, tx, PagingGroup{Number: "650", Name: "Warehouse", DepartmentID: f.main,
				Members: members(b, a), Senders: SendersListed, SenderList: members(a), MaxSeconds: 120})
			return err
		})
		g, err := GetPagingGroup(f.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(MemberIDs(g.Members), []int64{b, a}) || !slices.Equal(MemberIDs(g.SenderList), []int64{a}) || g.MaxSeconds != 120 {
			t.Fatalf("read back %+v", g)
		}
		err = f.try(func(tx *store.Tx) error {
			_, err := f.s.CreatePagingGroup(f.ctx, tx, PagingGroup{Number: "651", Name: "X", DepartmentID: f.main, Senders: "nobody"})
			return err
		})
		wantProblem(t, err, ErrSendersInvalid)
		err = f.try(func(tx *store.Tx) error {
			_, err := f.s.CreatePagingGroup(f.ctx, tx, PagingGroup{Number: "651", Name: "X", DepartmentID: f.main, MaxSeconds: 99999})
			return err
		})
		wantProblem(t, err, ErrMaxSecondsInvalid)
		// Another mode drops the list of senders.
		g.Senders = SendersEveryone
		f.tx(func(tx *store.Tx) error { return f.s.UpdatePagingGroup(f.ctx, tx, g) })
		if g, _ = GetPagingGroup(f.ctx, db, id); len(g.SenderList) != 0 {
			t.Errorf("senders kept: %+v", g.SenderList)
		}
		f.calls.Changed()
		dest, err := f.calls.Directory().ResolveNumber(f.ctx, "650")
		if err != nil || dest.Kind != KindPagingGroup {
			t.Fatalf("directory: %+v %v", dest, err)
		}
		f.tx(func(tx *store.Tx) error { return f.s.DeletePagingGroup(f.ctx, tx, id) })
		if _, taken, _ := calling.Lookup(f.ctx, db, "650"); taken {
			t.Error("the number is still taken")
		}
	})
}

func TestIntercomSettings(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		set, err := GetIntercom(f.ctx, db)
		if err != nil || set.Code != "*90" || set.Scope != IntercomDepartment {
			t.Fatalf("defaults %+v %v", set, err)
		}
		for _, bad := range []IntercomSettings{{Code: "9", Scope: IntercomOff}, {Code: "*12345", Scope: IntercomOff}, {Code: "*8", Scope: "all"}} {
			if err := f.try(func(tx *store.Tx) error { return f.s.SetIntercom(f.ctx, tx, bad) }); err == nil {
				t.Errorf("%+v was taken", bad)
			}
		}
		f.tx(func(tx *store.Tx) error {
			return f.s.SetIntercom(f.ctx, tx, IntercomSettings{Code: "#77", Scope: IntercomEveryone})
		})
		f.calls.Changed()
		set, _ = f.s.Intercom(f.ctx)
		if set.Code != "#77" || set.Scope != IntercomEveryone {
			t.Fatalf("saved %+v", set)
		}
		// The code and an extension's number lead to intercom.
		x := f.extension("201", f.main)
		rt := &Runtime{Source: f.s}
		dest, err := rt.Directory(f.calls.Directory()).ResolveNumber(f.ctx, "#77201")
		if err != nil || dest.Kind != KindIntercom || dest.ID != idText(x) {
			t.Fatalf("intercom number: %+v %v", dest, err)
		}
		if _, err := rt.Directory(f.calls.Directory()).ResolveNumber(f.ctx, "#77999"); !errors.Is(err, engine.ErrUnknown) {
			t.Fatalf("an unknown extension behind the code: %v", err)
		}
		// A code saved on the Dial codes page that this page would not take
		// as new still lets the scope change here.
		f.tx(func(tx *store.Tx) error {
			return forwarding.SetFeatureCodeOf(f.ctx, tx, FeatureIntercom, "#77#", f.s.now())
		})
		f.tx(func(tx *store.Tx) error {
			return f.s.SetIntercom(f.ctx, tx, IntercomSettings{Code: "#77#", Scope: IntercomOff})
		})
		if set, _ := GetIntercom(f.ctx, db); set.Code != "#77#" || set.Scope != IntercomOff {
			t.Fatalf("saved %+v", set)
		}
	})
}

func TestTheAutoAnswerDataNamesItsSources(t *testing.T) {
	for _, v := range Vendors() {
		if len(v.Sources) == 0 || len(v.Headers) == 0 {
			t.Errorf("vendor %s has no source or no headers", v.ID)
		}
	}
	for _, id := range []string{"yealink", "snom", "fanvil", "grandstream"} {
		if VendorFor(id).ID != id {
			t.Errorf("vendor %s is missing", id)
		}
	}
	if VendorFor("unknown").ID != "generic" {
		t.Error("an unknown vendor does not fall back to the generic headers")
	}
	if _, err := parseAutoAnswer([]byte(`{"default":"x","vendors":[{"id":"a","headers":{"A":"b"},"sources":["s"]}]}`)); err == nil {
		t.Error("a default that is not listed was taken")
	}
	vars := AutoAnswerVariables("grandstream")
	if vars["PJSIP_HEADER(add,Call-Info)"] != "answer-after=0" || len(vars) != 1 {
		t.Errorf("grandstream variables %v", vars)
	}
}

// The engine knows which provisioned phone uses a device, a DECT base's
// handsets too, and learns of a change when the routes say so (#315).
func TestTheStoreKnowsThePhoneOfADevice(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		device := func(number string) (id int64) {
			t.Helper()
			ext := f.extension(number, f.main)
			f.tx(func(tx *store.Tx) (err error) {
				id, _, err = f.calls.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
				return err
			})
			return id
		}
		desk, base, handset, other := device("201"), device("202"), device("203"), device("204")
		phone := func(mac, model string, dev int64) {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				now := store.TimeValue(time.Now())
				_, err := tx.Exec(f.ctx, `INSERT INTO phones (mac, model, device_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, mac, model, dev, now, now)
				return err
			})
		}
		phone("000413aabb01", "snom-m900", base)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `INSERT INTO phone_handsets (phone_id, slot, device_id) SELECT id, 2, ? FROM phones`, handset)
			return err
		})
		want := func(when string, models map[int64]string) {
			t.Helper()
			for dev, model := range models {
				if got := f.s.PhoneModel(f.ctx, idText(dev)); got != model {
					t.Errorf("%s: device %d is on %q, want %q", when, dev, got, model)
				}
			}
		}
		f.calls.Changed()
		want("with a base", map[int64]string{base: "snom-m900", handset: "snom-m900", desk: "", other: ""})
		phone("001565aabb01", "yealink-t54w", desk)
		f.s.Invalidate()
		want("after a new phone", map[int64]string{base: "snom-m900", desk: "yealink-t54w", other: ""})
	})
}

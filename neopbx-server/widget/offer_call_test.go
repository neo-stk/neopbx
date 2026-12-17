package widget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	// The ring groups' destination kind, for a widget's call destination.
	_ "github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// The offer of a call (#516) is off at 0, else 30 to 1800 seconds, and
// only on a widget whose calls are on.
func TestTheOfferOfACallNeedsTheCallsAndKeepsItsBounds(t *testing.T) {
	withCalls := func(offer int) Widget {
		w := New()
		w.Name, w.DepartmentID = "Fernhill IT", "1"
		w.CallEnabled, w.CallDestination = true, &calling.Destination{Kind: "ring_group", ID: "1"}
		w.OfferCallAfterSeconds = offer
		return w
	}
	if New().OfferCallAfterSeconds != 0 {
		t.Errorf("a new widget offers a call after %d seconds", New().OfferCallAfterSeconds)
	}
	for _, offer := range []int{0, 30, 90, 1800} {
		w := withCalls(offer)
		if err := w.Check(); err != nil {
			t.Errorf("an offer after %d seconds with calls on: %v", offer, err)
		}
	}
	for _, offer := range []int{-1, 1, 29, 1801, 86400} {
		w := withCalls(offer)
		if err := w.Check(); !errors.Is(err, ErrLimitsInvalid) {
			t.Errorf("an offer after %d seconds: %v", offer, err)
		}
	}
	off := New()
	off.Name, off.DepartmentID = "Fernhill IT", "1"
	if err := off.Check(); err != nil {
		t.Errorf("no offer without calls: %v", err)
	}
	off.OfferCallAfterSeconds = 60
	if err := off.Check(); !errors.Is(err, ErrLimitsInvalid) {
		t.Errorf("an offer without calls: %v", err)
	}
}

// The setting goes into the store and back, and goes to 0 with the calls
// when the call destination is deleted.
func TestTheOfferOfACallIsStored(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFilesWorld(t, db)
		rg, err := db.Insert(f.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '600', 'Front desk', ?, ?)`,
			f.w.DepartmentID, store.TimeValue(f.now), store.TimeValue(f.now))
		if err != nil {
			t.Fatal(err)
		}
		f.w.CallEnabled, f.w.CallDestination, f.w.OfferCallAfterSeconds = true, &calling.Destination{Kind: "ring_group", ID: idText(rg)}, 90
		if err := db.InTx(f.ctx, func(tx *store.Tx) error { return Update(f.ctx, tx, f.now, &f.w) }); err != nil {
			t.Fatal(err)
		}
		id, _ := ParseID(f.w.ID)
		got, err := Get(f.ctx, db, id)
		if err != nil || got.OfferCallAfterSeconds != 90 {
			t.Fatalf("read back: %d %v", got.OfferCallAfterSeconds, err)
		}
		var again Widget
		if err := db.InTx(f.ctx, func(tx *store.Tx) error {
			again = New()
			again.Name, again.DepartmentID, again.CallEnabled, again.CallDestination = "Shop", f.w.DepartmentID, true, f.w.CallDestination
			again.OfferCallAfterSeconds = 1800
			_, err := Create(f.ctx, tx, f.now, &again)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		all, err := All(f.ctx, db)
		if err != nil || len(all) != 2 || all[0].OfferCallAfterSeconds != 90 || all[1].OfferCallAfterSeconds != 1800 {
			t.Fatalf("all widgets: %+v %v", all, err)
		}
		// The ring group goes: its column pair is cleared and the calls
		// with their offer go off.
		if err := db.InTx(f.ctx, func(tx *store.Tx) error {
			_, err := calling.ReleaseDestination(f.ctx, tx, calling.Destination{Kind: "ring_group", ID: idText(rg)})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		got, err = Get(f.ctx, db, id)
		if err != nil || got.CallEnabled || got.OfferCallAfterSeconds != 0 {
			t.Fatalf("after the call destination went: calls %v, offer %d, %v", got.CallEnabled, got.OfferCallAfterSeconds, err)
		}
		if err := db.InTx(f.ctx, func(tx *store.Tx) error { return Update(f.ctx, tx, f.now, &got) }); err != nil {
			t.Errorf("a change after the call destination went: %v", err)
		}
	})
}

// The config says when to offer a call only while the widget offers
// calls now: calls on, the call engine ready, inside the office hours.
func TestTheConfigOffersACallOnlyWhileCallsAreOffered(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		theConfigOffersACall(t, db)
	})
}

func theConfigOffersACall(t *testing.T, db *store.DB) {
	ctx := context.Background()
	ready, hours := true, engine.HoursOpen
	s := NewService(Options{DB: db, Inbox: &MemoryInbox{}, CallsReady: func() bool { return ready },
		Hours: func(context.Context, string, time.Time) (engine.HoursState, error) { return hours, nil }})
	w := New()
	w.Name, w.ID, w.DepartmentID, w.ScheduleID = "Fernhill IT", "1", "1", "3"
	w.CallEnabled, w.CallDestination, w.OfferCallAfterSeconds = true, &calling.Destination{Kind: "ring_group", ID: "1"}, 90
	if got := s.Config(ctx, w, "192.0.2.1", "en"); got.OfferCallAfterSeconds != 90 || !got.CallOnline {
		t.Errorf("with calls on: offer %d, calls %v", got.OfferCallAfterSeconds, got.CallOnline)
	}
	hours = engine.HoursClosed
	if got := s.Config(ctx, w, "192.0.2.1", "en").OfferCallAfterSeconds; got != 0 {
		t.Errorf("outside the office hours: offer %d", got)
	}
	hours = engine.HoursOpen
	ready = false
	if got := s.Config(ctx, w, "192.0.2.1", "en").OfferCallAfterSeconds; got != 0 {
		t.Errorf("without the call engine: offer %d", got)
	}
	ready = true
	w.CallEnabled = false
	if got := s.Config(ctx, w, "192.0.2.1", "en").OfferCallAfterSeconds; got != 0 {
		t.Errorf("with calls off: offer %d", got)
	}
	w.CallEnabled, w.OfferCallAfterSeconds = true, 0
	if got := s.Config(ctx, w, "192.0.2.1", "en").OfferCallAfterSeconds; got != 0 {
		t.Errorf("with no offer set: offer %d", got)
	}
}

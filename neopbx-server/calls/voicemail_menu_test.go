//go:build calls

package calls_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// menuOffice is Alice (201) and Bob (202) with statuses and voicemail on a
// store and the carrier simulator's lines. The simulator's number
// menuNumber leads to the dial-in menu. The prompts have no sound pack
// here; the menu takes its keys all the same.
type menuOffice struct {
	pbx      *calls.PBX
	db       *store.DB
	statuses *forwarding.Store
	svc      *voicemail.Service
}

// menuNumber leads to the dial-in menu, menuPIN opens Bob's box, and
// refusedNumber lies in a range nobody may call.
var (
	menuNumber    = carriersim.AddressDID(2)
	refusedNumber = carriersim.ToneNumber(phonefarm.Tones[5])
)

const menuPIN = "482615"

func startMenuOffice(t *testing.T) *menuOffice {
	t.Helper()
	db := storetest.Migrated(t)
	ctx := context.Background()
	now := store.TimeValue(time.Now())
	for _, x := range []struct {
		id     int64
		number string
	}{{1, "201"}, {2, "202"}} {
		if _, err := db.Exec(ctx, `INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (?, ?, 1, ?, ?, ?)`,
			x.id, x.number, "Ext "+x.number, now, now); err != nil {
			t.Fatal(err)
		}
	}
	o := &menuOffice{db: db, statuses: forwarding.New(db, nil)}
	svc, err := voicemail.New(voicemail.Options{DB: db, Secret: "a-call-test-secret-of-some-length", MediaDir: t.TempDir(), Refresh: time.Second})
	must(t, err)
	o.svc = svc
	svc.SetStatuses(o.statuses)
	must(t, svc.Refresh(ctx))
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		b, err := voicemail.BoxOfExtension(ctx, tx, 2)
		if err != nil {
			return err
		}
		if err := svc.SetPIN(ctx, tx, b, menuPIN); err != nil {
			return err
		}
		on := true
		return voicemail.UpdateBox(ctx, tx, b, voicemail.Patch{DialOut: &on}, []string{"en"}, time.Now())
	}))
	must(t, svc.Refresh(ctx))
	o.pbx = calls.Start(t, calls.Setup{
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Extensions: []calls.Extension{
			{ID: "1", Number: "201", Name: "Alice Example", DepartmentID: "1", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "2", Number: "202", Name: "Bob Example", DepartmentID: "1", OutboundCallerID: carriersim.AddressDID(1), Devices: []calls.Device{{ID: "b1"}}},
		},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			r.DIDs[menuNumber] = engine.DID{Number: menuNumber, TrunkID: calls.TrunkAddress, DepartmentID: "1", Destination: engine.Ref{Kind: voicemail.KindMenu, ID: "1"}}
			r.Refused = []string{refusedNumber}
			return r
		},
		Destinations: func(*calls.PBX) *engine.Destinations {
			d := engine.NewDestinations(20 * time.Second)
			forwarding.Register(d, forwarding.Options{Source: o.statuses})
			svc.Register(d)
			return d
		},
		DialCodes: func(*calls.PBX) *engine.DialCodes {
			codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*97", Feature: voicemail.FeatureMenu}})
			svc.RegisterDialCodes(codes)
			return codes
		},
	})
	return o
}

func (o *menuOffice) status(t *testing.T, ctx context.Context, want forwarding.Status) {
	t.Helper()
	for {
		info, err := o.statuses.GetStatus(ctx, o.db, 2)
		must(t, err)
		if info.Status == want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Bob's status is %s, want %s", info.Status, want)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// TestTheStatusSetInTheVoicemailMenuRulesTheNextCall: Bob sets do not
// disturb in the menu on his own phone and Alice's call does not ring it;
// he sets available again and the next call rings, and both hear each
// other.
func TestTheStatusSetInTheVoicemailMenuRulesTheNextCall(t *testing.T) {
	t.Parallel()
	o := startMenuOffice(t)
	pbx := o.pbx
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	set := func(key string, want forwarding.Status) {
		t.Helper()
		menu, err := b1.Dial(ctx, "*97")
		must(t, err)
		must(t, menu.WaitAnswered(ctx))
		must(t, menu.SendDTMF(ctx, "5"))
		time.Sleep(500 * time.Millisecond)
		must(t, menu.SendDTMF(ctx, key))
		o.status(t, ctx, want)
		must(t, menu.Hangup(ctx))
	}
	set("3", forwarding.DND)
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rang(rec, "b1") || rec.AnsweredBy != nil {
		t.Fatalf("Bob's phone rang on do not disturb: %+v", rec)
	}
	set("1", forwarding.Available)
	out, err = a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

// TestTheVoicemailMenuDialsOutAsTheExtension: a caller from outside opens
// Bob's box with its PIN and dials a number. The provider gets the call
// with Bob's number, and the caller hears the far end. A number in a
// refused range and an emergency number reach no provider.
func TestTheVoicemailMenuDialsOutAsTheExtension(t *testing.T) {
	t.Parallel()
	o := startMenuOffice(t)
	pbx := o.pbx
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	login := func() *phonefarm.Call {
		t.Helper()
		in, err := outside.Dial(ctx, menuNumber)
		must(t, err)
		must(t, in.WaitAnswered(ctx))
		must(t, in.SendDTMF(ctx, "202#"))
		time.Sleep(500 * time.Millisecond)
		must(t, in.SendDTMF(ctx, menuPIN+"#"))
		time.Sleep(time.Second)
		must(t, in.SendDTMF(ctx, "6"))
		time.Sleep(500 * time.Millisecond)
		return in
	}
	tone := phonefarm.Tones[6]
	call := login()
	must(t, call.SendDTMF(ctx, carriersim.National(carriersim.ToneNumber(tone))+"#"))
	must(t, call.Hears(ctx, tone))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.CallerNumber != carriersim.AddressDID(1) || sim.Number != carriersim.National(carriersim.ToneNumber(tone)) {
		t.Errorf("the provider saw %+v", sim)
	}
	must(t, call.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.CallerIDPresented != carriersim.AddressDID(1) || rec.Outcome != engine.OutcomeAnswered || rec.TrunkID == "" {
		t.Errorf("the call went out as %q, outcome %s: %+v", rec.CallerIDPresented, rec.Outcome, rec)
	}

	call = login()
	must(t, call.SendDTMF(ctx, carriersim.National(refusedNumber)+"#"))
	rec, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.Outcome != engine.OutcomeBlocked || wentOut(rec) {
		t.Errorf("a number in a refused range: %s, %+v", rec.Outcome, rec.Legs)
	}

	call = login()
	must(t, call.SendDTMF(ctx, "112#"))
	time.Sleep(2 * time.Second)
	must(t, call.Hangup(ctx))
	rec, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	if rec.Emergency || rec.Direction == engine.DirectionEmergency || wentOut(rec) {
		t.Errorf("an outside caller reached the emergency number: %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

// TestTheVoicemailMenuCallsNoEmergencyNumberBack: a message that names the
// emergency number as its caller reaches the emergency sink neither from the
// person's own phone nor from outside. The same phone dialling the number
// does, and an ordinary message is called back.
func TestTheVoicemailMenuCallsNoEmergencyNumberBack(t *testing.T) {
	t.Parallel()
	o := startMenuOffice(t)
	pbx := o.pbx
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	set, err := voicemail.LoadSettings(ctx, o.db)
	must(t, err)
	set.Callback, set.CallbackOutside = true, true
	must(t, o.db.InTx(ctx, func(tx *store.Tx) error {
		if err := voicemail.SaveSettings(ctx, tx, set, time.Now()); err != nil {
			return err
		}
		b, err := voicemail.BoxOfExtension(ctx, tx, 2)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file) VALUES (?, '112', ?, 1000, 1, 'voicemail/messages/1/abcdef012345.wav')`,
			b.ID, store.TimeValue(time.Now().Add(-time.Hour)))
		return err
	}))
	must(t, o.svc.Refresh(ctx))
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	b1 := pbx.Phone("b1")
	refused := func(id string, call *phonefarm.Call, list string) {
		t.Helper()
		must(t, call.SendDTMF(ctx, list))
		time.Sleep(time.Second)
		must(t, call.SendDTMF(ctx, "2"))
		time.Sleep(2 * time.Second)
		must(t, call.Hangup(ctx))
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.Emergency || rec.Direction == engine.DirectionEmergency || wentOut(rec) {
			t.Errorf("a message called the emergency number back: %+v", rec)
		}
		if !slices.ContainsFunc(rec.Segments, func(s engine.Segment) bool { return s.Result == "call_back_refused" }) {
			t.Errorf("the menu did not refuse the call back: %+v", rec.Segments)
		}
	}
	own, err := b1.Dial(ctx, "*97")
	must(t, err)
	must(t, own.WaitAnswered(ctx))
	time.Sleep(500 * time.Millisecond)
	refused("c1", own, "1")
	in, err := outside.Dial(ctx, menuNumber)
	must(t, err)
	must(t, in.WaitAnswered(ctx))
	must(t, in.SendDTMF(ctx, "202#"))
	time.Sleep(500 * time.Millisecond)
	must(t, in.SendDTMF(ctx, menuPIN+"#"))
	time.Sleep(time.Second)
	// Still new: it has no file here, so nobody heard it
	refused("c2", in, "1")
	if recs := waitRecords(t, pbx, func(recs []carriersim.Record) bool { return len(recs) >= 1 }); len(recs) != 1 {
		t.Errorf("the simulator got more than the call from outside: %+v", recs)
	}

	direct, err := b1.Dial(ctx, "112")
	must(t, err)
	must(t, direct.Hears(ctx, carriersim.EmergencyTone))
	must(t, direct.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c3")
	must(t, err)
	if !rec.Emergency || rec.Direction != engine.DirectionEmergency {
		t.Errorf("dialled directly it is no emergency call: %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

// wentOut reports whether the call asked a provider for anything.
func wentOut(r engine.CallRecord) bool {
	for _, l := range r.Legs {
		if l.Role == engine.RoleCallee {
			return true
		}
	}
	return false
}

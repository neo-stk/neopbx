//go:build calls

package calls_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// Alice and bob talk in a room that is recorded, and alice calls a person
// outside into it. The person hears nothing of the room until they press
// the key, then the notice, then the room; the file holds the tone of all
// three sides and no notice, and the call went out with alice's caller ID.
func TestARecordedConferenceCallsAPersonOutside(t *testing.T) {
	t.Parallel()
	src := &roomSource{room: engine.ConferenceRoom{ID: "1", Number: "800", Name: "Weekly call", DepartmentID: "1", Announce: engine.AnnounceNone}}
	// The engine asks for the room recorder from its own goroutine
	var ready atomic.Pointer[recordingSvc]
	pbx, svc := recordingPBXWith(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", OutboundCallerID: carriersim.AddressDID(1), Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}, nil, nil, func(s *calls.Setup) {
		s.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}}
		s.Routing = func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, map[string]string{}) }
		s.Resolve, s.Engine = conferenceSetup(src).Resolve, func(p *calls.PBX, c *engine.Config) {
			conferenceSetup(src).Engine(p, c)
			c.Conferences.Companion = func() engine.ConferenceCompanion { return ready.Load().Room() }
		}
	})
	ready.Store(svc)
	ctx := pbx.WaitRegistered()
	now := store.TimeValue(time.Now())
	_, err := svc.db.Exec(ctx, `INSERT INTO conference_rooms (id, department_id, number, name, created_at, updated_at) VALUES (1, 1, '800', 'Weekly call', ?, ?)`, now, now)
	must(t, err)
	rule := recording.RuleRow{Name: "Weekly call", Enabled: true, AppliesTo: recording.AppliesConferenceRoom, TargetID: "1", Mode: recording.ModeAlways,
		Announcement: recording.AnnounceNotice}
	must(t, recording.CheckRule(ctx, svc.db, &rule))
	_, err = recording.CreateRule(ctx, svc.db, rule, time.Now())
	must(t, err)
	must(t, svc.Reload(ctx))

	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	alice, err := a1.Dial(ctx, "800")
	must(t, err)
	must(t, alice.WaitAnswered(ctx))
	bob, err := b1.Dial(ctx, "800")
	must(t, err)
	must(t, bob.WaitAnswered(ctx))
	must(t, alice.Hears(ctx, noticeTone))
	must(t, bob.Hears(ctx, noticeTone))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))

	number := pbx.Carrier.Phones()[0].Number
	id, err := pbx.Engine().ConferenceCallIn(ctx, "1", engine.ConferenceCall{Number: carriersim.National(number), AsExtensionID: "1", Name: "Dana"})
	must(t, err)
	dana, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, dana.Answer(ctx))
	must(t, dana.HearsSilence(ctx))
	if s := src.state(); len(s.Members) != 2 || len(s.Calling) != 1 || s.Calling[0].State != engine.ConferenceRinging {
		t.Errorf("before the key: %d people, calling %+v", len(s.Members), s.Calling)
	}
	must(t, dana.SendDTMF(ctx, "1"))
	must(t, dana.Hears(ctx, noticeTone))
	must(t, dana.StopsHearing(ctx, noticeTone))
	for _, tone := range []float64{a1.Tone(), b1.Tone()} {
		must(t, dana.Hears(ctx, tone))
	}
	must(t, alice.Hears(ctx, outside.Tone()))
	must(t, bob.Hears(ctx, outside.Tone()))
	if s := src.state(); len(s.Members) != 3 || !s.Recording.Recording || s.Members[2].Party.Name != "Dana" {
		t.Errorf("with dana: %+v", s)
	}
	time.Sleep(2 * time.Second)

	must(t, dana.Hangup(ctx))
	must(t, bob.Hangup(ctx))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return !s.Recording.Recording && len(s.Members) == 1 }))
	must(t, alice.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, id)
	must(t, err)
	if rec.From.ExtensionID != "1" || rec.OutsideFor != "1" || rec.Direction != engine.DirectionOutbound {
		t.Errorf("the call outside is not alice's: %+v", rec)
	}
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.CallerNumber != carriersim.AddressDID(1) {
		t.Errorf("the provider saw %q, want alice's caller ID", sim.CallerNumber)
	}

	// A room's recording has no call of its own
	row := waitReady(t, svc, "")
	if row.ConferenceRoomID != "1" || row.Channels != 1 || len(row.ExtensionIDs) != 0 {
		t.Errorf("recording %+v", row)
	}
	file := channels(t, svc, row)[0]
	for who, tone := range map[string]float64{"alice": a1.Tone(), "bob": b1.Tone(), "dana": outside.Tone()} {
		if !anyHeard(file, tone) {
			t.Errorf("the recording does not hold %s", who)
		}
	}
	if anyHeard(file, noticeTone) {
		t.Error("the recording holds the notice: it started before the notice ended")
	}
	pbx.AssertIdle(pbx.Context())
}

// Bob has a recorded room on hold while the notice plays. When he comes
// back he hears it, and no file holds his tone from before that (#2721).
func TestWhoeverMissedTheRoomsNoticeOnHoldHearsItFirst(t *testing.T) {
	t.Parallel()
	src := &roomSource{room: engine.ConferenceRoom{ID: "1", Number: "800", Name: "Weekly call", DepartmentID: "1", Announce: engine.AnnounceNone}}
	// The engine asks for the room recorder from its own goroutine
	var ready atomic.Pointer[recordingSvc]
	pbx, svc := recordingPBXWith(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}, nil, nil, func(s *calls.Setup) {
		s.Resolve, s.Engine = conferenceSetup(src).Resolve, func(p *calls.PBX, c *engine.Config) {
			conferenceSetup(src).Engine(p, c)
			c.Conferences.Companion = func() engine.ConferenceCompanion { return ready.Load().Room() }
		}
	})
	ready.Store(svc)
	ctx := pbx.Context()
	now := store.TimeValue(time.Now())
	_, err := svc.db.Exec(ctx, `INSERT INTO conference_rooms (id, department_id, number, name, created_at, updated_at) VALUES (1, 1, '800', 'Weekly call', ?, ?)`, now, now)
	must(t, err)
	rule := recording.RuleRow{Name: "Weekly call", Enabled: true, AppliesTo: recording.AppliesConferenceRoom, TargetID: "1", Mode: recording.ModeAlways,
		Announcement: recording.AnnounceNotice}
	must(t, recording.CheckRule(ctx, svc.db, &rule))
	_, err = recording.CreateRule(ctx, svc.db, rule, time.Now())
	must(t, err)
	must(t, svc.Reload(ctx))

	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	alice, err := a1.Dial(ctx, "800")
	must(t, err)
	must(t, alice.WaitAnswered(ctx))
	bob, err := b1.Dial(ctx, "800")
	must(t, err)
	must(t, bob.WaitAnswered(ctx))
	must(t, alice.Hears(ctx, noticeTone))
	must(t, bob.Hold(ctx))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(2 * time.Second)

	must(t, bob.Resume(ctx))
	must(t, bob.Hears(ctx, noticeTone))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(2 * time.Second)
	must(t, bob.Hangup(ctx))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return !s.Recording.Recording && len(s.Members) == 1 }))
	must(t, alice.Hangup(ctx))

	var rows []recording.Row
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		rows, _, err = recording.List(context.Background(), svc.db, recording.Filter{Scope: "1=1", Limit: 10})
		must(t, err)
		if len(rows) == 2 && rows[0].State == recording.StateReady && rows[1].State == recording.StateReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("want two recordings, one before bob came back and one after: %+v", rows)
		}
		svc.Changed() // wakes the service's loop
	}
	slices.SortFunc(rows, func(a, b recording.Row) int { return a.StartedAt.Compare(b.StartedAt.Time) })
	before, after := channels(t, svc, rows[0])[0], channels(t, svc, rows[1])[0]
	if !anyHeard(before, a1.Tone()) || anyHeard(before, b1.Tone()) {
		t.Error("the first file must hold alice and not bob, who had not heard the notice")
	}
	if !anyHeard(after, b1.Tone()) {
		t.Error("the second file does not hold bob, who heard the notice")
	}
	for i, file := range [][]int16{before, after} {
		if anyHeard(file, noticeTone) {
			t.Errorf("file %d holds the notice", i+1)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

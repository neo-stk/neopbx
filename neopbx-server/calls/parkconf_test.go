//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Parking, conference rooms and hot desking through the real Asterisk,
// with the audio checked by frequency (docs/parking.md,
// docs/conferences.md, docs/hot-desking.md).

// parkSetup is alice, bob and carol with the slot 700 (timeout as given).
func parkSetup(timeout time.Duration) calls.Setup {
	slots := engine.StaticParkSlots{{ID: "s1", Number: "700", Name: "Front desk", Timeout: timeout}}
	return calls.Setup{
		Extensions: aliceBobCarol(),
		Resolve: func(n string) (engine.Destination, bool) {
			ref, ok := engine.ResolveParkNumber(n, engine.DefaultParkCodes, slots)
			return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: n}, ok
		},
		Engine: func(_ *calls.PBX, c *engine.Config) { c.Parking = &engine.Parking{Source: slots} },
	}
}

// Bob's phone parks alice on 700 with a blind transfer; alice hears music
// while she waits, and carol dials 700 and talks with her both ways.
func TestAPhoneParksACallAndAnotherDialsTheSlot(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, parkSetup(time.Minute))
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	a1, c1 := pbx.Phone("a1"), pbx.Phone("c1")

	must(t, in.Transfer(ctx, "700"))
	if code, err := in.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("bob's park: %d %v", code, err)
	}
	must(t, in.WaitEnded(ctx))
	must(t, out.HearsOtherAudio(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool {
		return len(r.Segments) > 0 && r.Segments[len(r.Segments)-1].Kind == "park"
	}); err != nil {
		t.Fatal(err)
	}
	parked, err := pbx.Engine().Parked(ctx)
	must(t, err)
	if len(parked["s1"]) != 1 || parked["s1"][0].Parker.ExtensionID != "bob" {
		t.Fatalf("parked %+v", parked)
	}

	taker, err := c1.Dial(ctx, "700")
	must(t, err)
	must(t, taker.WaitAnswered(ctx))
	must(t, taker.HearsOnly(ctx, a1.Tone()))
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, taker.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "park:bob:retrieved", "talk:carol:answered")
	pbx.AssertIdle(ctx)
}

// A parked call nobody takes rings the parker again, with the parked
// party's number on the display, and they talk once the parker answers.
func TestAParkedCallComesBackToTheParkersPhone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, parkSetup(4*time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, in := answered(t, pbx)
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	must(t, in.Transfer(ctx, "700"))
	must(t, in.WaitEnded(ctx))
	back, err := b1.WaitCall(ctx)
	must(t, err)
	if got := back.Remote(); got.User != "201" {
		t.Errorf("the returning call shows %+v, want alice", got)
	}
	must(t, back.Answer(ctx))
	must(t, back.HearsOnly(ctx, a1.Tone()))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "park:bob:timeout", "ring:bob:answered", "talk:bob:answered")
	pbx.AssertIdle(ctx)
}

// conferenceSetup is alice, bob and carol with the room 800.
type roomSource struct {
	room engine.ConferenceRoom
	pin  string
	mu   sync.Mutex
	last engine.ConferenceState
}

func (s *roomSource) ConferenceRoom(_ context.Context, id string) (engine.ConferenceRoom, bool, error) {
	return s.room, id == s.room.ID, nil
}

func (s *roomSource) CheckPIN(_ string, pin string) engine.ConferenceRole {
	if pin == s.pin {
		return engine.ConferenceParticipant
	}
	return ""
}

func (s *roomSource) state() engine.ConferenceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func conferenceSetup(src *roomSource) calls.Setup {
	return calls.Setup{
		Extensions: aliceBobCarol(),
		Resolve: func(n string) (engine.Destination, bool) {
			return engine.Destination{Kind: engine.DestinationConferenceRoom, ID: src.room.ID, Number: n}, n == src.room.Number
		},
		Engine: func(_ *calls.PBX, c *engine.Config) {
			c.Conferences = &engine.Conferences{Source: src, OnChange: func(s engine.ConferenceState) {
				src.mu.Lock()
				src.last = s
				src.mu.Unlock()
			}}
		},
	}
}

// waitState waits until the room's live state meets cond.
func waitState(ctx context.Context, src *roomSource, cond func(engine.ConferenceState) bool) error {
	for {
		if cond(src.state()) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the room's state is %+v: %w", src.state(), ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func memberOf(s engine.ConferenceState, extension string) (engine.ConferenceMember, bool) {
	for _, m := range s.Members {
		if m.Party.Extension == extension {
			return m, true
		}
	}
	return engine.ConferenceMember{}, false
}

// Three phones dial the room: each hears the other two, a muted person is
// no longer heard by the others, talk detection says who speaks, and the
// room's bridge goes when the last person leaves.
func TestThreePhonesMeetInAConferenceRoom(t *testing.T) {
	t.Parallel()
	src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", Announce: engine.AnnounceNone}}
	pbx := calls.Start(t, conferenceSetup(src))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	phones := []*phonefarm.Phone{pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")}
	var legs []*phonefarm.Call
	for _, p := range phones {
		c, err := p.Dial(ctx, "800")
		must(t, err)
		must(t, c.WaitAnswered(ctx))
		legs = append(legs, c)
	}
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 3 }))
	for i, c := range legs {
		for j, p := range phones {
			if i != j {
				if err := c.Hears(ctx, p.Tone()); err != nil {
					t.Fatalf("%s does not hear %s: %v", phones[i].User(), p.User(), err)
				}
			}
		}
	}
	// Every phone plays its tone without a pause, so talk detection says
	// all three speak.
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool {
		for _, m := range s.Members {
			if !m.Talking {
				return false
			}
		}
		return true
	}))
	alice, _ := memberOf(src.state(), "201")
	must(t, pbx.Engine().ConferenceMute(ctx, "r1", alice.CallID, true))
	must(t, legs[1].StopsHearing(ctx, phones[0].Tone()))
	must(t, legs[1].Hears(ctx, phones[2].Tone()))
	must(t, legs[2].StopsHearing(ctx, phones[0].Tone()))
	must(t, pbx.Engine().ConferenceMute(ctx, "r1", alice.CallID, false))
	must(t, legs[1].Hears(ctx, phones[0].Tone()))

	for _, c := range legs {
		must(t, c.Hangup(ctx))
	}
	for _, id := range []string{"c1", "c2", "c3"} {
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredAt.IsZero() {
			t.Errorf("call %s: %s answered at %v", id, rec.Outcome, rec.AnsweredAt)
		}
	}
	pbx.AssertIdle(ctx)
}

// A room with a PIN takes a caller who dials it and ends the call of one
// who dials a wrong PIN three times.
func TestAConferenceRoomAsksForItsPIN(t *testing.T) {
	t.Parallel()
	src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Board", AskPIN: true, Announce: engine.AnnounceNone}, pin: "582946"}
	pbx := calls.Start(t, conferenceSetup(src))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	in1, err := a1.Dial(ctx, "800")
	must(t, err)
	must(t, in1.WaitAnswered(ctx))
	must(t, in1.SendDTMF(ctx, "582946#"))
	in2, err := b1.Dial(ctx, "800")
	must(t, err)
	must(t, in2.WaitAnswered(ctx))
	must(t, in2.SendDTMF(ctx, "582946#"))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 2 }))
	must(t, in1.HearsOnly(ctx, b1.Tone()))
	must(t, in2.HearsOnly(ctx, a1.Tone()))

	wrong, err := c1.Dial(ctx, "800")
	must(t, err)
	must(t, wrong.WaitAnswered(ctx))
	for i := 0; i < 3; i++ {
		must(t, wrong.SendDTMF(ctx, "111111#"))
	}
	must(t, wrong.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c3")
	must(t, err)
	if rec.Outcome != engine.OutcomeConferenceRefused {
		t.Errorf("the wrong PIN's call ended with %s", rec.Outcome)
	}
	if _, in := memberOf(src.state(), "203"); in {
		t.Error("carol got in with a wrong PIN")
	}
	must(t, in1.Hangup(ctx))
	must(t, in2.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// A shared desk phone logs in with *77* and the extension's number and
// PIN; a call to that extension then rings it with audio both ways, and
// after *77* alone it no longer rings for the extension.
func TestASharedDeskPhoneRingsForWhoLoggedIn(t *testing.T) {
	t.Parallel()
	ctx0 := context.Background()
	db := storetest.Migrated(t)
	const secret = "test-only-server-secret-of-some-length"
	cs, err := calling.New(db, secret)
	must(t, err)
	desks := hotdesk.For(cs)
	must(t, desks.UseSecret(secret))
	main, err := access.DefaultDepartment(ctx0, db)
	must(t, err)
	var exts []calls.Extension
	devOf := map[string]string{}
	extOf := map[string]int64{}
	must(t, db.InTx(ctx0, func(tx *store.Tx) error {
		for _, x := range []struct{ number, name, dev string }{{"201", "Alice Example", "a"}, {"202", "Bob Example", "b"}, {"290", "Hot desk", "d"}} {
			ext, err := cs.CreateExtension(ctx0, tx, calling.Extension{Number: x.number, DepartmentID: main, Name: x.name, Enabled: true})
			if err != nil {
				return err
			}
			dev, password, err := cs.CreateDevice(ctx0, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
			if err != nil {
				return err
			}
			id := strconv.FormatInt(dev, 10)
			devOf[x.dev], extOf[x.number] = id, ext
			exts = append(exts, calls.Extension{ID: strconv.FormatInt(ext, 10), Number: x.number, Name: x.name,
				Devices: []calls.Device{{ID: id, Password: password}}})
		}
		if _, err := desks.Enable(ctx0, tx, mustInt(devOf["d"]), "", ""); err != nil {
			return err
		}
		yes, pin := true, "582946"
		return desks.SaveUser(ctx0, tx, extOf["201"], &yes, &pin)
	}))
	cs.Changed()
	pbx := calls.Start(t, calls.Setup{Extensions: exts, Engine: func(_ *calls.PBX, c *engine.Config) {
		c.Directory = desks.Directory(cs.Directory())
		c.Destinations = engine.NewDestinations(20 * time.Second)
		desks.Register(c.Destinations, nil)
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	desk, alice, bob := pbx.Phone(devOf["d"]), pbx.Phone(devOf["a"]), pbx.Phone(devOf["b"])

	login, err := desk.Dial(ctx, "*77*201")
	must(t, err)
	must(t, login.WaitAnswered(ctx))
	must(t, login.SendDTMF(ctx, "582946#"))
	must(t, login.WaitEnded(ctx))
	hotdesk.Wait()
	if got := desks.LoggedIn(ctx, devOf["d"]); got != strconv.FormatInt(extOf["201"], 10) {
		t.Fatalf("logged in %q", got)
	}

	call, err := bob.Dial(ctx, "201")
	must(t, err)
	atDesk, err := desk.WaitCall(ctx)
	must(t, err)
	atHome, err := alice.WaitCall(ctx)
	must(t, err)
	must(t, atDesk.Answer(ctx))
	must(t, atHome.WaitEnded(ctx))
	must(t, call.HearsOnly(ctx, desk.Tone()))
	must(t, atDesk.HearsOnly(ctx, bob.Tone()))
	must(t, call.Hangup(ctx))
	must(t, atDesk.WaitEnded(ctx))

	logout, err := desk.Dial(ctx, "*77*")
	must(t, err)
	must(t, logout.WaitEnded(ctx))
	hotdesk.Wait()
	if got := desks.LoggedIn(ctx, devOf["d"]); got != "" {
		t.Fatalf("still logged in: %q", got)
	}
	again, err := bob.Dial(ctx, "201")
	must(t, err)
	home, err := alice.WaitCall(ctx)
	must(t, err)
	rec, err := pbx.WaitRecord(ctx, "c4", func(r engine.CallRecord) bool { return len(r.Legs) >= 2 })
	must(t, err)
	if _, rang := calls.Leg(rec, devOf["d"]); rang {
		t.Errorf("the desk rang for alice after the logout: %+v", rec.Legs)
	}
	must(t, again.Hangup(ctx))
	must(t, home.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

func mustInt(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

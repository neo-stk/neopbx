//go:build calls

package calls_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// limitGuard lets an extension have max outside calls at once, and none
// at all to a number in spent.
type limitGuard struct {
	max   int
	mu    sync.Mutex
	spent map[string]bool
}

func (g *limitGuard) CountryAllowed(engine.Extension, string) bool { return true }

func (g *limitGuard) Admit(_ engine.Extension, e164 string, live []engine.LiveOutside) string {
	if g.max > 0 && len(live) >= g.max {
		return engine.GuardTooManyCalls
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.spent[e164] {
		return engine.GuardDailyMinutes
	}
	return ""
}

// spend uses up the minutes to e164 while calls are up.
func (g *limitGuard) spend(e164 string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.spent[e164] = true
}

func (g *limitGuard) OutsideEnded(string, string, engine.LiveOutside) {}

func (g *limitGuard) MaxDuration(engine.Extension) time.Duration { return 0 }

func (g *limitGuard) MaxInternalDuration(engine.Extension) time.Duration { return 0 }

// Bob talks to alice, holds her and calls an outside number at the
// carrier simulator that rings. His phone then joins the two calls while
// the outside number still rings (REFER with Replaces, the number in
// Refer-To) (#1140).
func TestATransferToARingingOutsideCallFollowsTheCallLimits(t *testing.T) {
	t.Parallel()
	target := carriersim.RingingNumber(7)
	// The trunk dials in the national form, as the simulator records it.
	national := "0" + target[3:]
	for _, tc := range []struct {
		name    string
		guard   *limitGuard
		refused bool
	}{
		// One outside call at a time: the ringing call is that one and
		// ends for the transfer, so alice goes to the number.
		{"one outside call at a time", &limitGuard{max: 1}, false},
		// The minutes to the number are spent: refused, and bob keeps
		// both calls with the outside number still ringing.
		{"minutes spent", &limitGuard{spent: map[string]bool{}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) { r.Guard = tc.guard }))
			ctx := pbx.Context()
			first, in := answered(t, pbx)
			must(t, in.Hold(ctx))
			must(t, first.HearsOtherAudio(ctx))
			consult, err := pbx.Phone("b1").Dial(ctx, national)
			must(t, err)
			must(t, consult.WaitRinging(ctx))
			// The number rings at the simulator, not only in bob's ear.
			_, err = pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Number == national })
			must(t, err)
			if tc.refused {
				tc.guard.spend(target)
			}

			err = in.AttendedTransferTo(ctx, consult, national)
			// What follows gets a budget of its own: the two calls before
			// the transfer take most of one on a busy runner, and the
			// last step ran out of it (#1270).
			ctx = pbx.Context()
			if tc.refused {
				if err == nil {
					code, werr := in.WaitTransferResult(ctx)
					if werr != nil || code < 300 {
						t.Fatalf("bob's transfer: %d %v, want it refused", code, werr)
					}
				}
				short, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				if consult.WaitEnded(short) == nil {
					t.Fatal("the ringing consultation call ended")
				}
				recs := waitRecords(t, pbx, placedCalls(1, national))
				if len(recs) != 1 || recs[0].Number != national || recs[0].Ended() {
					t.Fatalf("the carrier saw %+v, want the one call still ringing", recs)
				}
				must(t, consult.Hangup(ctx))
				must(t, first.Hangup(ctx))
				must(t, in.WaitEnded(ctx))
				pbx.AssertIdle(ctx)
				return
			}
			must(t, err)
			if code, err := in.WaitTransferResult(ctx); err != nil || code != 200 {
				t.Fatalf("bob's transfer: %d %v", code, err)
			}
			must(t, consult.WaitEnded(ctx))
			must(t, in.WaitEnded(ctx))
			// The consultation call ended and alice's call rings the
			// number instead.
			_, err = pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Number == national && r.Ended() })
			must(t, err)
			_, err = pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Number == national && !r.Ended() })
			must(t, err)
			recs := waitRecords(t, pbx, placedCalls(2, national))
			if len(recs) != 2 {
				t.Errorf("the carrier saw %d calls, want the ended consultation call and alice's", len(recs))
			}
			must(t, first.HearsOtherAudio(ctx))
			must(t, first.Hangup(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}

// A transfer a call limit refuses leaves both of bob's calls as they
// were, each with audio both ways: the outside number answers the
// consultation call and talks to bob, then bob holds it and talks to
// alice again (#1140).
func TestARefusedTransferToARingingOutsideCallKeepsBothCallsWithAudio(t *testing.T) {
	t.Parallel()
	guard := &limitGuard{spent: map[string]bool{}}
	pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) { r.Guard = guard }))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	number := carriersim.PhoneNumber(1)
	national := "0" + number[3:]
	first, in := answered(t, pbx)
	must(t, in.Hold(ctx))
	consult, err := pbx.Phone("b1").Dial(ctx, national)
	must(t, err)
	ringing, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, ringing.Ring(ctx))
	must(t, consult.WaitRinging(ctx))
	guard.spend(number)

	if err := in.AttendedTransferTo(ctx, consult, national); err == nil {
		if code, err := in.WaitTransferResult(ctx); err != nil || code < 300 {
			t.Fatalf("bob's transfer: %d %v, want it refused", code, err)
		}
	}
	must(t, ringing.Answer(ctx))
	must(t, consult.WaitAnswered(ctx))
	must(t, consult.HearsOnly(ctx, outside.Tone()))
	must(t, ringing.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, consult.Hold(ctx))
	must(t, in.Resume(ctx))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, first.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	if recs := waitRecords(t, pbx, placedCalls(1, national)); len(recs) != 1 {
		t.Errorf("the carrier saw %+v, want only the consultation call", recs)
	}
	must(t, consult.Hangup(ctx))
	must(t, ringing.WaitEnded(ctx))
	must(t, first.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// Alice may have one outside call at once. She sends her outside call to
// 112 with her phone: the emergency call does not count against her
// limit, so her next outside call goes out while the emergency service is
// still on the first.
func TestAnEmergencyCallDoesNotCountAgainstTheCallsAtOnce(t *testing.T) {
	t.Parallel()
	const first, second = "+493023125043", "+493023125044"
	setup := outsideSetup(func(r *engine.Routing) { r.Guard = &limitGuard{max: 1, spent: map[string]bool{}} })
	setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: first}, {User: "outside-two", Number: second}}}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	one, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	two, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside-two")
	must(t, err)
	a1 := pbx.Phone("a1")
	out, err := a1.Dial(ctx, "0"+first[3:])
	must(t, err)
	in, err := one.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.Transfer(ctx, "112"))
	must(t, in.HearsOnly(ctx, carriersim.EmergencyTone))
	if rec, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return r.Emergency }); err != nil || rec.OutsideFor != "alice" {
		t.Fatalf("the call sent to 112: %+v %v", rec, err)
	}
	next, err := a1.Dial(ctx, "0"+second[3:])
	must(t, err)
	in2, err := two.WaitCall(ctx)
	must(t, err)
	must(t, in2.Answer(ctx))
	must(t, next.WaitAnswered(ctx))
	must(t, next.HearsOnly(ctx, two.Tone()))
	must(t, next.Hangup(ctx))
	must(t, in2.WaitEnded(ctx))
	must(t, in.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

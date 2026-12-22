//go:build calls

package faxcalls_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// Fax listening next to the call (docs/fax.md, Fax detection), with the
// real Asterisk, the carrier simulator's fax peer and phones of the farm:
// a number that listens rings its destination as fast as one that does
// not, a fax stops the ringing phones and lands in the box, a voice call
// that a person answers stays a call, and a person can take a call as a
// fax.

// The numbers of these tests: one that listens and one that does not,
// both for Alice, and one that listens for the ring group 7 of Bob and
// Carol.
var (
	listening = carriersim.AddressDID(6)
	plain     = carriersim.AddressDID(8)
	toGroup   = carriersim.AddressDID(9)
)

// ringDelayBound is how much later a phone may ring for a number that
// listens than for one that does not. Listening adds the answer and one
// variable, two ARI requests on the loopback that take milliseconds; the
// bound leaves room for a busy CI machine. Listening before the routing,
// as NeoPBX did before, rang the phones five seconds late.
const ringDelayBound = time.Second

func listenSetup(t *testing.T, results chan engine.FaxResult) calls.Setup {
	s := faxSetup(false, results, func(r *engine.Routing) {
		box := engine.Ref{Kind: engine.DestinationFax, ID: "box1"}
		toAlice := engine.Ref{Kind: engine.DestinationExtension, ID: "alice"}
		r.DIDs[listening] = engine.DID{Number: listening, TrunkID: calls.TrunkAddress, DepartmentID: "d1",
			Destination: toAlice, FaxDetect: box, FaxDetectSeconds: 5}
		r.DIDs[plain] = engine.DID{Number: plain, TrunkID: calls.TrunkAddress, DepartmentID: "d1", Destination: toAlice}
		r.DIDs[toGroup] = engine.DID{Number: toGroup, TrunkID: calls.TrunkAddress, DepartmentID: "d1",
			Destination: engine.Ref{Kind: ringgroups.KindRingGroup, ID: "7"}, FaxDetect: box, FaxDetectSeconds: 5}
	})
	s.PhoneTimeout = 30 * time.Second
	s.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}}
	s.Extensions = append(s.Extensions,
		calls.Extension{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "c1"}}})
	return s
}

// groupSetup is listenSetup with the ring group 7 (Bob and Carol, ring
// all) behind toGroup.
func groupSetup(t *testing.T, results chan engine.FaxResult) calls.Setup {
	s := listenSetup(t, results)
	s.Extensions = []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "3", Number: "203", Name: "Carol Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "c1"}}},
	}
	inner := s.Extend
	s.Extend = func(p *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
		dir = inner(p, dests, dir)
		rt := &ringgroups.Runtime{Source: &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{
			"7": {ID: 7, Number: "600", Name: "Support", Strategy: ringgroups.StrategyRingAll, RingSeconds: 20,
				Members: []ringgroups.Member{{ExtensionID: 2}, {ExtensionID: 3}}},
		}}}
		rt.Register(dests)
		return rt.Directory(dir)
	}
	return s
}

// ringDelay calls number from the simulator's phone and returns how long
// it took until Alice's phone got the call, and the call.
func ringDelay(t *testing.T, ctx context.Context, pbx *calls.PBX, outside *phonefarm.Phone, number string) (time.Duration, *phonefarm.Call, *phonefarm.Call) {
	t.Helper()
	start := time.Now()
	out, err := outside.Dial(ctx, number)
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	took := time.Since(start)
	must(t, in.Ring(ctx))
	return took, out, in
}

func median(ds []time.Duration) time.Duration {
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

// A voice call to a number that listens rings the phone as fast as a call
// to a number that does not, and the caller hears ringing in the call,
// which is answered from the start.
func TestAListeningNumberRingsAsFastAsAPlainOne(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	var on, off []time.Duration
	n := 0
	for i := 0; i < 3; i++ {
		for _, number := range []string{listening, plain} {
			n++
			d, out, in := ringDelay(t, ctx, pbx, outside, number)
			if number == listening {
				on = append(on, d)
				// Answered for the listening: ringing comes as audio.
				must(t, out.WaitAnswered(ctx))
				must(t, out.HearsOtherAudio(ctx))
			} else {
				off = append(off, d)
			}
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			if _, err := pbx.WaitEnded(ctx, "c"+itoa(n)); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("from the call to Alice's phone: listening %v (median %v), not listening %v (median %v)", on, median(on), off, median(off))
	if diff := median(on) - median(off); diff > ringDelayBound {
		t.Fatalf("a number that listens rings %v later than one that does not, more than %v", diff, ringDelayBound)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxHungUp {
		t.Fatalf("segments %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// A fax to a number that listens while Alice's phone rings for it: the
// phone stops ringing as answered elsewhere (no missed call) and the page
// lands in the box.
func TestAFaxStopsTheRingingPhoneAndLandsInTheBox(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: listening,
		From: "+493023125703", Pages: tiff, AudioOnly: true})
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	waitCancelledElsewhere(t, ctx, in)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	rec, err := pbx.WaitEnded(ctx, r.CallID)
	must(t, err)
	wantLeg(t, rec, "a1", engine.LegAnsweredElsewhere)
	if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxHeard {
		t.Fatalf("segments %+v", rec.Segments)
	}
	t.Logf("heard the fax machine %v after the answer", rec.Segments[0].EndedAt.Sub(rec.Segments[0].StartedAt))
	pbx.AssertIdle(ctx)
}

// The same for a ring group: both members ring at once and stop for the
// fax.
func TestAFaxStopsARingGroupAndLandsInTheBox(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, groupSetup(t, results))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: toGroup,
		From: "+493023125704", Pages: tiff, AudioOnly: true})
	must(t, err)
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, bob.Ring(ctx))
	must(t, carol.Ring(ctx))
	waitCancelledElsewhere(t, ctx, bob)
	waitCancelledElsewhere(t, ctx, carol)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	if _, err := pbx.WaitEnded(ctx, r.CallID); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

// A voice call that Alice answers while the number listens stays a call:
// audio both ways, keys both ways, and neither a ringback tone nor a
// steady tone at the calling tone's 1100 Hz sends it to the box.
func TestAnAnsweredVoiceCallOnAListeningNumberStaysACall(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	s := listenSetup(t, results)
	inner := s.Routing
	s.Routing = func(p *calls.PBX) *engine.Routing {
		r := inner(p)
		d := r.DIDs[listening]
		d.FaxDetectSeconds = 30 // a long listening, so only the answer ends it
		r.DIDs[listening] = d
		return r
	}
	pbx := calls.Start(t, s)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	_, out, in := ringDelay(t, ctx, pbx, outside, listening)
	must(t, in.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	a1 := pbx.Phone("a1")
	must(t, out.HearsOnly(ctx, a1.Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.SendDTMF(ctx, "1234"))
	must(t, in.WaitDTMF(ctx, "1234"))
	must(t, in.SendDTMF(ctx, "56"))
	must(t, out.WaitDTMF(ctx, "56"))
	for _, tone := range []float64{425, 1100} {
		out.SetTone(tone)
		must(t, in.Hears(ctx, tone))
		wait, cancel := context.WithTimeout(ctx, 3*time.Second)
		<-wait.Done()
		cancel()
	}
	out.SetTone(outside.Tone())
	must(t, out.HearsOnly(ctx, a1.Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	select {
	case r := <-results:
		t.Fatalf("a fax result for a voice call: %+v", r)
	default:
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxAnswered {
		t.Fatalf("segments %+v", rec.Segments)
	}
	if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a1" {
		t.Fatalf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

// A fax machine calls a number that does not listen and Alice answers:
// she takes the call as a fax, her side ends and the page lands in the
// box. Bob, who is not on the call, cannot.
func TestAPersonTakesACallAsAFax(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: plain,
		From: "+493023125705", Pages: tiff, AudioOnly: true})
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	rec, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)
	box := engine.Ref{Kind: engine.DestinationFax, ID: "box1"}
	if err := pbx.Engine().TakeAsFax(ctx, rec.ID, "bob", box); !errors.Is(err, engine.ErrNotParty) {
		t.Fatalf("Bob took a call he is not on: %v", err)
	}
	// Alice hears the fax machine and takes the call two seconds after
	// she answered.
	must(t, in.HearsOtherAudio(ctx))
	if err := pbx.Engine().TakeAsFax(ctx, rec.ID, "alice", box); err != nil {
		t.Fatal(err)
	}
	must(t, in.WaitEnded(ctx))
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 || r.CallID != rec.ID {
		t.Fatalf("result %+v", r)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	rec, err = pbx.WaitEnded(ctx, rec.ID)
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a1" {
		t.Fatalf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

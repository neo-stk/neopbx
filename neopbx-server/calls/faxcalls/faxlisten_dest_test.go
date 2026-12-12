//go:build calls

package faxcalls_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

// Voice calls on a listening number with the real Asterisk, beyond a
// ringing phone: a caller's key in a menu works while the call listens,
// and a refused call sounds busy in the answered call and ends as busy
// once the listening is over.

var toMenu = carriersim.AddressDID(11)

// A voice caller on a listening number that goes to a menu presses a key
// while the call listens: the key works and the call stays a call.
func TestAKeyInAMenuOfAListeningNumberStaysAVoiceCall(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	s := listenSetup(t, results)
	inner := s.Routing
	s.Routing = func(p *calls.PBX) *engine.Routing {
		r := inner(p)
		r.DIDs[toMenu] = engine.DID{Number: toMenu, TrunkID: calls.TrunkAddress, DepartmentID: "d1",
			Destination: engine.Ref{Kind: ivr.Kind, ID: "1"}, FaxDetect: engine.Ref{Kind: engine.DestinationFax, ID: "box1"}, FaxDetectSeconds: 30}
		return r
	}
	menus := menuStore{1: salesMenu()}
	extend := s.Extend
	s.Extend = func(p *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
		dir = extend(p, dests, dir)
		speaker := ivr.ToneSpeaker{Dir: toneDir, Tones: map[string]float64{"ivr.welcome": greetingTone}, Fallback: []float64{optionTone}}
		dests.Register(ivr.Kind, &ivr.Resolver{Menus: menus, Speaker: speaker,
			Extensions: func(context.Context) ([]engine.Extension, error) { return nil, nil }})
		return menuDirectory{Directory: dir, menus: menus}
	}
	pbx := calls.Start(t, s)
	ctx := pbx.WaitRegistered()
	files := map[string][]byte{}
	for _, hz := range []float64{greetingTone, optionTone} {
		files[fmt.Sprintf("neopbx/ivr-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: files}))
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, toMenu)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, greetingTone))
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxAnswered {
		t.Fatalf("segments %+v", rec.Segments)
	}
	select {
	case r := <-results:
		t.Fatalf("a fax result for a voice call: %+v", r)
	default:
	}
	pbx.AssertIdle(ctx)
}

// Alice refuses a call for a listening number: the caller, answered for
// the listening, hears the busy tone, and the call ends as busy.
func TestARefusedCallOnAListeningNumberSoundsBusy(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	_, out, in := ringDelay(t, ctx, pbx, outside, listening)
	must(t, out.WaitAnswered(ctx))
	start := time.Now()
	must(t, in.Reject(ctx, 486))
	must(t, out.Hears(ctx, 425))
	must(t, out.WaitEnded(ctx))
	took := time.Since(start)
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	t.Logf("busy for %v, outcome %s cause %d, segments %+v", took, rec.Outcome, rec.Cause, rec.Segments)
	if rec.Outcome != engine.OutcomeBusy || took < 3*time.Second {
		t.Errorf("outcome %s after %v", rec.Outcome, took)
	}
	pbx.AssertIdle(ctx)
}

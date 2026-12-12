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
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// A fax on a listening number whose destination is no ringing phone, with
// the real Asterisk: it leaves a queue (the caller waits in a holding
// bridge with music while the agents ring), stops a menu's greeting, and
// lands in the box when the person it rings refuses the call.

var toQueue = carriersim.AddressDID(10)

func TestAFaxLeavesAQueueAndLandsInTheBox(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	s := listenSetup(t, results)
	inner := s.Routing
	s.Routing = func(p *calls.PBX) *engine.Routing {
		r := inner(p)
		r.DIDs[toQueue] = engine.DID{Number: toQueue, TrunkID: calls.TrunkAddress, DepartmentID: "d1",
			Destination: engine.Ref{Kind: queues.Kind, ID: "q1"}, FaxDetect: engine.Ref{Kind: engine.DestinationFax, ID: "box1"}, FaxDetectSeconds: 5}
		return r
	}
	m := queues.New(queues.Options{RetryPause: time.Second})
	q := support(func(q *queues.Queue) { q.Strategy = queues.RingAll })
	s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		m.Register(cfg.Destinations)
		cfg.Directory = m.Directory(cfg.Directory)
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			must(t, m.Attach(ctx, eng))
			must(t, m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}))
		}
	}
	pbx := calls.Start(t, s)
	ctx := faxContext(t)
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: toQueue,
		From: "+493023125971", Pages: tiff, AudioOnly: true})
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
	rec, err := pbx.WaitEnded(ctx, r.CallID)
	must(t, err)
	t.Logf("outcome %s, segments %+v", rec.Outcome, rec.Segments)
	l, err := m.Live(ctx, "q1")
	must(t, err)
	t.Logf("queue counters %+v, waiting %d", l.Counters, l.Waiting)
	if l.Waiting != 0 || l.Counters.Answered != 0 || l.Counters.Missed != 0 {
		t.Errorf("queue after the fax: waiting %d, counters %+v", l.Waiting, l.Counters)
	}
	pbx.AssertIdle(ctx)
}

func TestAFaxStopsAMenuGreetingAndLandsInTheBox(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	s := listenSetup(t, results)
	inner := s.Routing
	s.Routing = func(p *calls.PBX) *engine.Routing {
		r := inner(p)
		r.DIDs[toMenu] = engine.DID{Number: toMenu, TrunkID: calls.TrunkAddress, DepartmentID: "d1",
			Destination: engine.Ref{Kind: ivr.Kind, ID: "1"}, FaxDetect: engine.Ref{Kind: engine.DestinationFax, ID: "box1"}, FaxDetectSeconds: 5}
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
	ctx := faxContext(t)
	files := map[string][]byte{}
	for _, hz := range []float64{greetingTone, optionTone} {
		files[fmt.Sprintf("neopbx/ivr-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: files}))
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: toMenu,
		From: "+493023125972", Pages: tiff, AudioOnly: true})
	must(t, err)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	rec, err := pbx.WaitEnded(ctx, r.CallID)
	must(t, err)
	t.Logf("outcome %s, segments %+v", rec.Outcome, rec.Segments)
	pbx.AssertIdle(ctx)
}

// A fax machine calls a listening number and Alice's phone refuses at
// once: the caller hears the busy tone, the listening goes on and the
// page lands in the box.
func TestAFaxLandsInTheBoxWhenThePersonRefuses(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: listening,
		From: "+493023125973", Pages: tiff, AudioOnly: true})
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Reject(ctx, 486))
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	rec, err := pbx.WaitEnded(ctx, r.CallID)
	must(t, err)
	if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxHeard {
		t.Fatalf("segments %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}

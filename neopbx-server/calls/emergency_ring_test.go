//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// An emergency call whose first line rings without an answer moves on to
// the next line after the emergency ring time and reaches the emergency
// sink there, with the engine up and in the failsafe alike (#2264). The
// test sets the least ring time, so it runs quickly.
func TestAnEmergencyCallLeavesALineThatOnlyRingsWithAndWithoutTheEngine(t *testing.T) {
	t.Parallel()
	const ring = astconf.MinEmergencyRingSeconds * time.Second
	p := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RingEmergency: carriersim.Address},
		Routing: func(p *calls.PBX) *engine.Routing {
			// The address line first, the registration line after it
			r := calls.SimRouting(p, nil)
			r.EmergencyRing = ring
			return r
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cid := cfg.Emergency.Route[0].CallerID
			cfg.Emergency.Route = []astconf.EmergencyHop{{TrunkID: calls.TrunkAddress, CallerID: cid},
				{TrunkID: calls.TrunkRegistration, CallerID: cid}}
			cfg.Emergency.RingSeconds = astconf.MinEmergencyRingSeconds
			return nil
		},
	})
	p.WaitRegistered()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	call := func(device string) time.Duration {
		t.Helper()
		start := time.Now()
		out, err := p.Phone(device).Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		took := time.Since(start)
		must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, out.Hangup(ctx))
		return took
	}
	if took := call("b1"); took < ring || took > ring+15*time.Second {
		t.Errorf("engine: answered after %s, want the ring time of %s and a few seconds", took, ring)
	}
	rec, err := p.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.Emergency || rec.TrunkID != calls.TrunkRegistration || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("engine: record emergency %v, line %q, %s; want the registration line, answered", rec.Emergency, rec.TrunkID, rec.Outcome)
	}
	left := false
	for _, l := range rec.Legs {
		left = left || l.TrunkID == calls.TrunkAddress && l.Result == engine.LegNoAnswer
	}
	if !left {
		t.Errorf("engine: no leg on the address line that only rang: %+v", rec.Legs)
	}

	p.StopEngine()
	if took := call("b2"); took < ring || took > ring+15*time.Second {
		t.Errorf("failsafe: answered after %s, want the ring time of %s and a few seconds", took, ring)
	}

	recs, err := p.Carrier.Records(ctx)
	must(t, err)
	rang, answered := 0, 0
	for _, r := range recs {
		switch {
		case !r.Emergency():
		case r.Trunk == carriersim.Address && r.AnsweredAt.IsZero():
			rang++
		case r.Trunk == carriersim.Registration && !r.AnsweredAt.IsZero():
			answered++
		default:
			t.Errorf("an emergency call the sink saw: %+v", r)
		}
	}
	if rang != 2 || answered != 2 {
		t.Errorf("the sink saw %d calls that only rang on the address line and %d answered on the registration line, want 2 and 2 (engine, failsafe)", rang, answered)
	}
	p.AssertIdle(ctx)
}

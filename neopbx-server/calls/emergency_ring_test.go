//go:build calls

package calls_test

import (
	"context"
	"fmt"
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

// The case of the review (#2264): the first line's control room answers
// only after the ring time, the second line refuses the call at once. The
// call leaves the first line at the ring time, meets the refusal and goes
// back to the first line, which now rings without the ring time and is
// answered, with the engine up and in the failsafe alike.
func TestAnEmergencyCallGoesBackToALineThatAnswersLateWithAndWithoutTheEngine(t *testing.T) {
	t.Parallel()
	goesBackToALineThatAnswersLate(t, 503)
}

// The same with a second line that refuses with 480, which Asterisk
// reports as NOANSWER like a line that rang out its ring time: the
// failsafe must not take the refusal for that, so it never dials the
// second line again and reaches the first one in its second try, as the
// engine does (#2264).
func TestAnEmergencyCallGoesBackToALineThatAnswersLateAfterA480WithAndWithoutTheEngine(t *testing.T) {
	t.Parallel()
	goesBackToALineThatAnswersLate(t, 480)
}

func goesBackToALineThatAnswersLate(t *testing.T, refusal int) {
	const ring = astconf.MinEmergencyRingSeconds * time.Second
	const late = ring + 10*time.Second
	p := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier: &carriersim.Options{RingEmergency: carriersim.Address, AnswerEmergencyAfter: late,
			RefuseEmergency: carriersim.Registration, RefuseEmergencyCode: refusal},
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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
	if took := call("b1"); took < ring+late || took > ring+late+15*time.Second {
		t.Errorf("engine: answered after %s, want the ring time of %s, then %s on the first line again", took, ring, late)
	}
	rec, err := p.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.Emergency || rec.TrunkID != calls.TrunkAddress || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("engine: record emergency %v, line %q, %s; want the address line, answered", rec.Emergency, rec.TrunkID, rec.Outcome)
	}
	var legs []string
	for _, l := range rec.Legs {
		if l.Role == engine.RoleCallee {
			legs = append(legs, l.TrunkID+" "+string(l.Result))
		}
	}
	if len(legs) != 3 || legs[0] != calls.TrunkAddress+" "+string(engine.LegNoAnswer) || legs[1][:len(calls.TrunkRegistration)] != calls.TrunkRegistration {
		t.Errorf("engine: line legs %v, want the address line left, the registration line refused, the address line again", legs)
	}

	p.StopEngine()
	if took := call("b2"); took < ring+late || took > ring+late+15*time.Second {
		t.Errorf("failsafe: answered after %s, want the ring time of %s, then %s on the first line again", took, ring, late)
	}

	recs, err := p.Carrier.Records(ctx)
	must(t, err)
	rang, answered, refused := 0, 0, 0
	for _, r := range recs {
		switch {
		case !r.Emergency():
		case r.Trunk == carriersim.Address && r.AnsweredAt.IsZero():
			rang++
		case r.Trunk == carriersim.Address:
			answered++
		case r.Trunk == carriersim.Registration && r.AnsweredAt.IsZero():
			refused++
		default:
			t.Errorf("an emergency call the sink saw: %+v", r)
		}
	}
	if rang != 2 || refused != 2 || answered != 2 {
		t.Errorf("the sink saw on the address line %d calls that only rang and %d answered, %d refused on the registration line; want 2 of each (engine, failsafe)",
			rang, answered, refused)
	}
	p.AssertIdle(ctx)
}

// With the engine down, an emergency call whose every line refuses it at
// once with 480 ends refused within seconds, and each line was dialled
// once: a refusal is no line that rang out its ring time, so the failsafe
// does not go back to it (#2264). Three lines, all on the simulator's
// address trunk, which refuses every emergency call.
func TestAnEmergencyCallEveryLineRefusesEndsInTheFailsafe(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RefuseEmergency: carriersim.Address, RefuseEmergencyCode: 480},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			var addr astconf.Trunk
			for _, tr := range cfg.Trunks {
				if tr.ID == calls.TrunkAddress {
					addr = tr
				}
			}
			cid := cfg.Emergency.Route[0].CallerID
			var route []astconf.EmergencyHop
			for i := 1; i <= 2; i++ {
				tr := addr
				tr.ID = fmt.Sprintf("x%02d", i)
				cfg.Trunks = append(cfg.Trunks, tr)
				route = append(route, astconf.EmergencyHop{TrunkID: tr.ID, CallerID: cid})
			}
			cfg.Emergency.Route = append(route, astconf.EmergencyHop{TrunkID: calls.TrunkAddress, CallerID: cid})
			cfg.Emergency.RingSeconds = astconf.MinEmergencyRingSeconds
			return nil
		},
	})
	ctx := p.WaitRegistered()
	p.StopEngine()
	// Far less than one ring time: a failsafe that dials a refusing line
	// again loops until this ends
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	out, err := p.Phone("b1").Dial(wait, "112")
	must(t, err)
	code, err := out.WaitFailed(wait)
	must(t, err)
	if took := time.Since(start); code != 503 || took > 10*time.Second {
		t.Errorf("the call ended with %d after %s, want 503 within seconds", code, took)
	}
	recs := waitRecords(t, p, func(recs []carriersim.Record) bool {
		ended := 0
		for _, r := range recs {
			if r.Emergency() && r.Ended() {
				ended++
			}
		}
		return ended >= 3
	})
	refused := 0
	for _, r := range recs {
		switch {
		case !r.Emergency():
		case r.Trunk == carriersim.Address && r.AnsweredAt.IsZero():
			refused++
		default:
			t.Errorf("an emergency call the sink saw: %+v", r)
		}
	}
	if refused != 3 {
		t.Errorf("the sink saw %d refused calls, want 3: each line once", refused)
	}
	p.AssertIdle(ctx)
}

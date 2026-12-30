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

// All lines of the emergency service are busy: it plays an announcement before it answers. The
// caller keeps their place in its queue, for three minutes on the only line, and longer than the
// ring time per line with another line to go. The service gets one call.
func TestAnEmergencyCallStaysInTheQueueOfTheEmergencyService(t *testing.T) {
	t.Parallel()
	const ring = astconf.MinEmergencyRingSeconds * time.Second
	for name, tc := range map[string]struct {
		after    time.Duration
		lines    []string
		restarts bool
	}{
		"the only line":      {3 * time.Minute, []string{calls.TrunkAddress}, false},
		"another line to go": {ring + 25*time.Second, []string{calls.TrunkAddress, calls.TrunkRegistration}, false},
		"another line to go, and the server restarts": {ring + 25*time.Second, []string{calls.TrunkAddress, calls.TrunkRegistration}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := calls.Start(t, calls.Setup{
				Extensions: failsafeUsers(),
				Carrier:    &carriersim.Options{RingEmergency: carriersim.Address, AnswerEmergencyAfter: tc.after, EmergencyPlays: true},
				Routing: func(p *calls.PBX) *engine.Routing {
					r := calls.SimRouting(p, nil)
					r.EmergencyRing = ring
					if len(tc.lines) == 1 {
						delete(r.Trunks, calls.TrunkRegistration)
					}
					r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: tc.lines}}
					return r
				},
			})
			p.WaitRegistered()
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
			defer cancel()
			began := time.Now()
			out, err := p.Phone("a1").Dial(ctx, "112")
			must(t, err)
			if tc.restarts {
				time.Sleep(5 * time.Second)
				p.StopEngine()
				p.StartEngine()
			}
			must(t, out.WaitAnswered(ctx))
			if took := time.Since(began); took < tc.after || took > tc.after+5*time.Second {
				t.Errorf("answered after %s, want %s", took, tc.after)
			}
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			recs, err := p.Carrier.Records(ctx)
			must(t, err)
			if len(recs) != 1 || recs[0].Trunk != carriersim.Address {
				t.Errorf("the emergency service got %+v, want one call", recs)
			}
			p.AssertIdle(ctx)
		})
	}
}

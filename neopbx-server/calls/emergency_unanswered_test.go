//go:build calls

package calls_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// With the server down, the failsafe ends an emergency call nobody answers once
// the last line has rung its time, ten minutes and here 20 seconds: the phones
// wait an hour by themselves (#3476). b1 has one line; b2 leaves it for a second one, which
// refuses the call, and goes back to it.
func TestTheFailsafeEndsAnEmergencyCallNobodyAnswers(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RingEmergency: carriersim.Address, RefuseEmergency: carriersim.Registration, RefuseEmergencyCode: 503},
		NoEngine:   true,
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			first := astconf.EmergencyHop{TrunkID: calls.TrunkAddress, CallerID: cfg.Emergency.Route[0].CallerID}
			cfg.Emergency.Route = []astconf.EmergencyHop{first, {TrunkID: calls.TrunkRegistration, CallerID: first.CallerID}}
			cfg.Emergency.RingSeconds, cfg.Emergency.LastRingSeconds = astconf.MinEmergencyRingSeconds, 20
			for i, d := range cfg.Devices {
				if d.ID == "b1" {
					cfg.Devices[i].EmergencyRoute = []astconf.EmergencyHop{first}
				}
			}
			return nil
		},
	})
	p.WaitRegistered()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const last = 20 * time.Second
	var wg sync.WaitGroup
	defer wg.Wait()
	for device, want := range map[string]time.Duration{"b1": last, "b2": last + astconf.MinEmergencyRingSeconds*time.Second} {
		start := time.Now()
		out, err := p.Phone(device).Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitRinging(ctx))
		wg.Go(func() {
			// The announcement that no line took the call comes before the end
			if _, err := out.WaitFailed(ctx); err != nil {
				t.Errorf("%s: %v", device, err)
			} else if took := time.Since(start); took < want || took > want+25*time.Second {
				t.Errorf("%s: the call ended after %s, want %s and the announcement", device, took, want)
			}
		})
	}
	wg.Wait()
	p.AssertIdle(ctx)
}

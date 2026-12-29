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

// Asterisk stands still as it is asked for the first line of an emergency call, and nothing comes
// back from the other line. The call leaves that one after a few seconds and goes out over the
// first, once: the provider has one call (#3465).
func TestAnEmergencyCallGoesBackToALineAsteriskDidNotDial(t *testing.T) {
	t.Parallel()
	armed := make(chan struct{}, 1)
	var pbx *calls.PBX
	var routing *engine.Routing
	setup := checksLines(calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			routing = calls.SimRouting(p, nil)
			routing.Emergency.TrunkID = calls.TrunkRegistration
			return routing
		},
	})
	lineChecks := setup.Engine
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		lineChecks(p, cfg)
		cfg.Asterisk = frozenDial{cfg.Asterisk, func() *calls.PBX { return pbx }, armed}
	}
	pbx = calls.Start(t, setup)
	rctx := pbx.WaitRegistered()
	provider := newWordlessProvider(t, pbx.Sandbox.IP, 0)
	line := routing.Trunks[calls.TrunkAddress]
	line.Address = "sip:" + pbx.Sandbox.IP
	routing.Trunks[calls.TrunkAddress] = line
	provider.comesBack(0) // for the first check
	_, err := pbx.Reconfigure(rctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.Port, tr.QualifySeconds = pbx.Sandbox.IP, provider.port(), 600
			}
		}
	})
	must(t, err)
	must(t, calls.CheckTrunkHosts(pbx.Config, []string{pbx.Sandbox.IP, pbx.Carrier.IP()}))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	waitContact(ctx, t, pbx, calls.TrunkAddress, "Avail")
	provider.comesBack(time.Hour)
	armed <- struct{}{}
	began := time.Now()
	out, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	took := time.Since(began)
	t.Logf("answered after %s; the silent provider saw %q", took, provider.requests())
	if took < 8*time.Second || took > 20*time.Second {
		t.Errorf("answered after %s, want 5 seconds for the dial and 4 for the silent line", took)
	}
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))
	if n := len(waitRecords(t, pbx, answeredEmergencies(1))); n != 1 {
		t.Errorf("the provider had %d calls", n)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.TrunkID != calls.TrunkRegistration {
		t.Errorf("the record says %s on line %q", rec.Outcome, rec.TrunkID)
	}
	pbx.AssertIdle(pbx.Context())
}

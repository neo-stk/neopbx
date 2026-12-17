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
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Both lines' first server is an address where nothing answers and their
// second server is the carrier (#213). A call from the second server's
// address is the address line's, with or without any failover; the
// registration line signs in at its second server and takes its calls
// there, and the line counts as registered while the first sign-in
// fails. Without the second server the same call from the carrier is
// refused, so it is the second server's match that lets it in.
func TestALineTakesCallsFromItsSecondServerAndSignsInThere(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, outsideSetup(nil))
	ctx := p.WaitRegistered()
	outside, err := p.Carrier.RegisterPhone(ctx, p.Farm, "outside")
	must(t, err)
	silent, err := p.Sandbox.NewIP(ctx)
	must(t, err)
	carrier := p.Carrier.IP()
	second := func(on bool) {
		t.Helper()
		if _, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
			for i := range cfg.Trunks {
				tr := &cfg.Trunks[i]
				tr.Host, tr.Second, tr.SecondRegisters = silent, nil, false
				if on {
					tr.Second = &astconf.TrunkServer{Host: carrier, Port: 5060}
					tr.SecondRegisters = tr.Mode == astconf.TrunkRegister
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		must(t, calls.CheckTrunkHosts(p.Config, []string{carrier, silent}))
	}
	second(true)

	// The registration line signs in at the second server
	heard := &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, heard)
	first, secondReg := engine.TrunkEndpointPrefix+calls.TrunkRegistration, astconf.SecondRegistration(calls.TrunkRegistration)
	deadline := time.Now().Add(60 * time.Second)
	for {
		at2, err := svc.RegistrationNow(ctx, secondReg)
		must(t, err)
		at1, err := svc.RegistrationNow(ctx, first)
		must(t, err)
		if at2.Status == "Registered" && at1.Status != "Registered" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after a minute the first sign-in is %+v and the second %+v, want the first failed and the second registered", at1, at2)
		}
		time.Sleep(time.Second)
	}
	regs, _ := heard.heard(first)
	if len(regs) == 0 || regs[len(regs)-1] != "Registered" {
		t.Errorf("the line was heard as %v, want registered while its second server holds the sign-in", regs)
	}
	if regs, _ := heard.heard(secondReg); len(regs) != 0 {
		t.Errorf("the second registration reached the live state as a line of its own: %v", regs)
	}

	answered := func(id, number, device, trunk string) {
		t.Helper()
		out, err := outside.Dial(ctx, number)
		must(t, err)
		in, err := p.Phone(device).WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, p.Phone(device).Tone()))
		must(t, in.HearsOnly(ctx, outside.Tone()))
		must(t, out.Hangup(ctx))
		rec, err := p.WaitEnded(ctx, id)
		must(t, err)
		if rec.DID != number || rec.TrunkID != trunk || rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("the call to %s came over %q with %s, want %s answered", number, rec.TrunkID, rec.Outcome, trunk)
		}
	}
	answered("c1", carriersim.AddressDID(2), "b1", calls.TrunkAddress)
	answered("c2", carriersim.RegistrationDID(1), "a1", calls.TrunkRegistration)
	p.AssertIdle(ctx)

	// Without the second server the carrier's call is no line's
	second(false)
	out, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err = p.Phone("b1").WaitCall(cctx)
	cancel()
	if err == nil {
		t.Fatal("a call from the carrier reached bob over the address line without its second server")
	}
	_ = out.Hangup(ctx)
}

//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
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

// An outside call over a line whose first server does not answer goes to
// the line's second server, the carrier, before any other line, and is
// the line's call there (#213).
func TestAnOutsideCallGoesToTheLinesSecondServerWhenTheFirstDoesNotAnswer(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, outsideSetup(func(r *engine.Routing) {
		tr := r.Trunks[calls.TrunkAddress]
		tr.Second = true
		r.Trunks[calls.TrunkAddress] = tr
		r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkAddress}}}
	}))
	ctx := p.WaitRegistered()
	silent, err := p.Sandbox.NewIP(ctx)
	must(t, err)
	carrier := p.Carrier.IP()
	if _, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.Second = silent, &astconf.TrunkServer{Host: carrier, Port: 5060}
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	must(t, calls.CheckTrunkHosts(p.Config, []string{carrier, silent}))

	// The first server says nothing at all, so the call leaves it after four
	// seconds, long before Asterisk's transaction timeout (32 s)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tone := phonefarm.Tones[4]
	began := time.Now()
	out, err := p.Phone("a1").Dial(ctx, carriersim.National(carriersim.ToneNumber(tone)))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	if took := time.Since(began); took < 4*time.Second || took > 20*time.Second {
		t.Errorf("answered after %s, want about 4 s", took)
	}
	must(t, out.HearsOnly(ctx, tone))
	sim, err := p.Carrier.WaitRecord(p.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.Trunk != carriersim.Address || sim.CallerNumber != carriersim.AddressDID(1) {
		t.Errorf("the carrier saw %+v, want the call over the address line with Alice's number", sim)
	}
	must(t, out.Hangup(ctx))
	rec, err := p.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.TrunkID != calls.TrunkAddress || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record: line %q, %s; want the address line, answered", rec.TrunkID, rec.Outcome)
	}
	p.AssertIdle(ctx)
}

// An emergency call whose line's first server does not answer reaches
// the emergency service at the line's second server, with the engine up
// and in the failsafe alike: the second server comes right after the
// line and is the only way left (#213).
func TestAnEmergencyCallReachesTheLinesSecondServerWithAndWithoutTheEngine(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			tr := r.Trunks[calls.TrunkAddress]
			tr.Second = true
			r.Trunks[calls.TrunkAddress] = tr
			// The registration line takes no emergency call here
			delete(r.Trunks, calls.TrunkRegistration)
			r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkAddress}}}
			return r
		},
	})
	wctx := p.WaitRegistered()
	silent, err := p.Sandbox.NewIP(wctx)
	must(t, err)
	carrier := p.Carrier.IP()
	var cid string
	if _, err := p.Reconfigure(wctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.Second = silent, &astconf.TrunkServer{Host: carrier, Port: 5060}
			}
		}
		cid = cfg.Emergency.Route[0].CallerID
		cfg.Emergency.Route = []astconf.EmergencyHop{{TrunkID: calls.TrunkAddress, CallerID: cid},
			{TrunkID: calls.TrunkAddress, CallerID: cid, Second: true}}
	}); err != nil {
		t.Fatal(err)
	}
	must(t, calls.CheckTrunkHosts(p.Config, []string{carrier, silent}))

	// Each call waits for the first server's INVITE to time out (32 s)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	call := func(device string) {
		t.Helper()
		out, err := p.Phone(device).Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, out.Hangup(ctx))
	}
	call("b1")
	rec, err := p.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.Emergency || rec.TrunkID != calls.TrunkAddress || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("engine: record emergency %v, line %q, %s; want the address line, answered", rec.Emergency, rec.TrunkID, rec.Outcome)
	}

	p.StopEngine()
	call("b2")
	reached := 0
	for _, r := range waitRecords(t, p, answeredEmergencies(2)) {
		if r.Emergency() && r.Trunk == carriersim.Address {
			reached++
			// The second server's leg carries the emergency caller ID
			// in From and P-Asserted-Identity, as the line's would
			if r.CallerNumber != cid || !strings.Contains(r.PAI, cid) {
				t.Errorf("the carrier saw caller %q, P-Asserted-Identity %q; want %s in both", r.CallerNumber, r.PAI, cid)
			}
		}
	}
	if reached != 2 {
		t.Errorf("the carrier took %d emergency calls over the address line, want 2 (engine, failsafe)", reached)
	}
	p.AssertIdle(ctx)
}

// Asterisk restarts while a line that does not sign in runs on its second server,
// since the first is dead. The line stays there: an emergency call right after it
// does not wait half a minute for the first (#3106).
func TestAnEmergencyCallAfterARestartGoesToTheServerThatAnswers(t *testing.T) {
	t.Parallel()
	s, _, _ := startNamedLines(t, "second-restart", nil)
	silent, err := s.sys.Sandbox.NewIP(s.sys.Context())
	must(t, err)
	for i := range s.model.Asterisk.Trunks {
		if tr := &s.model.Asterisk.Trunks[i]; tr.ID == calls.TrunkAddress {
			tr.Host, tr.Port, tr.Second = silent, 5060, &astconf.TrunkServer{Host: s.sys.Carrier.IP(), Port: 5060}
		}
	}
	routing := s.routing
	s.routing = func() *engine.Routing {
		r := routing()
		tr := r.Trunks[calls.TrunkAddress]
		tr.Second = true
		r.Trunks[calls.TrunkAddress] = tr
		delete(r.Trunks, calls.TrunkRegistration)
		r.Emergency.TrunkID = calls.TrunkAddress
		return r
	}
	s.start()
	// Asterisk starts with these servers. It sends no event for one that is dead
	// from its start on: the server learns it from the contacts.
	s.restarted(true)
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		if server, _ := s.svc.ServerOf(calls.TrunkAddress); server == pbx.ServerSecond {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("the line does not move to its second server")
		}
	}
	emergency := func(when string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		start := time.Now()
		out, err := s.sys.Phone("a1").Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		took := time.Since(start)
		must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, out.Hangup(ctx))
		t.Logf("%s: 112 was answered after %s", when, took.Round(time.Millisecond))
		if took > 15*time.Second {
			t.Errorf("%s: the emergency call waited %s for the dead server", when, took)
		}
	}
	emergency("before the restart")
	s.restarted(true)
	emergency("after the restart")
}

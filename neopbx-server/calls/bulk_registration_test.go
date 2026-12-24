//go:build calls

package calls_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// startBulkLine starts a PBX whose registration line signs in at a
// registrar that takes only registrations for a block of numbers (RFC
// 6140). Two numbers of the block lead to Alice and Bob.
func startBulkLine(t *testing.T, bulk bool) (*calls.PBX, *carriersim.BulkRegistrar) {
	t.Helper()
	sb := sandbox.Get(t)
	var reg *carriersim.BulkRegistrar
	setup := calls.Setup{
		Extensions: outsideUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Peers:      []string{sb.IP},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, map[string]string{carriersim.RegistrationDID(1): "alice", carriersim.RegistrationDID(7): "bob"})
			tr := r.Trunks[calls.TrunkRegistration]
			tr.Numbers = []string{carriersim.RegistrationDID(1), carriersim.RegistrationDID(7)}
			r.Trunks[calls.TrunkRegistration] = tr
			r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkRegistration}}}
			return r
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			var err error
			if reg, err = p.Carrier.NewBulkRegistrar(sb.IP); err != nil {
				return err
			}
			t.Cleanup(reg.Close)
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkRegistration {
					tr.Host, tr.Port, tr.BulkRegistration = sb.IP, reg.Port(), bulk
				}
			}
			return nil
		},
	}
	for i := range setup.Extensions {
		if setup.Extensions[i].ID == "bob" {
			setup.Extensions[i].OutboundCallerID = carriersim.RegistrationDID(7)
		}
	}
	return calls.Start(t, setup), reg
}

// A line that registers for a block of numbers signs in where only that is
// taken, gets the calls to every number of the block at the extension the
// number leads to, and calls out with a number of the block (#211).
func TestALineRegistersAWholeBlockOfNumbersAtOnce(t *testing.T) {
	t.Parallel()
	p, reg := startBulkLine(t, true)
	ctx := p.WaitRegistered()
	if refused := reg.Refused(); len(refused) != 0 {
		t.Errorf("the registrar refused: %v", refused)
	}
	outside, err := p.Carrier.RegisterPhone(ctx, p.Farm, "outside")
	must(t, err)

	for i, c := range []struct {
		n      int
		device string
	}{{1, "a1"}, {7, "b1"}} {
		number := carriersim.RegistrationDID(c.n)
		phone := p.Phone(c.device)
		out, err := outside.Dial(ctx, number)
		must(t, err)
		in, err := phone.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, phone.Tone()))
		must(t, in.HearsOnly(ctx, outside.Tone()))
		must(t, out.Hangup(ctx))
		rec, err := p.WaitEnded(ctx, []string{"c1", "c2"}[i])
		must(t, err)
		if rec.DID != number || rec.TrunkID != calls.TrunkRegistration || rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("the call to %s: number %s over %q, %s", number, rec.DID, rec.TrunkID, rec.Outcome)
		}
		called := reg.Called()
		if len(called) != i+1 || !strings.HasPrefix(called[i], "sip:"+number+"@") || strings.Contains(called[i], "bnc") {
			t.Errorf("the calls went to %v, want the last to %s without bnc", called, number)
		}
	}

	out, err := p.Phone("b1").Dial(ctx, carriersim.National(p.Carrier.Phones()[0].Number))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, in.HearsOnly(ctx, p.Phone("b1").Tone()))
	sim, err := p.Carrier.WaitRecord(p.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.Trunk != carriersim.Registration || sim.CallerNumber != carriersim.RegistrationDID(7) {
		t.Errorf("the provider saw %s showing %s, want the block's line showing %s", sim.Trunk, sim.CallerNumber, carriersim.RegistrationDID(7))
	}
	must(t, out.Hangup(ctx))
	p.AssertIdle(ctx)

	// Told to sign in again, Asterisk sends an unregister and a REGISTER:
	// both have the block's form
	before := len(reg.Accepted())
	_, err = p.Asterisk.CLI(ctx, "pjsip send register "+astconf.TrunkEndpoint(calls.TrunkRegistration))
	must(t, err)
	deadline := time.Now().Add(30 * time.Second)
	for {
		again := reg.Accepted()[before:]
		ended := slices.ContainsFunc(again, func(m string) bool { return sipHeader(m, "Expires") == "0" })
		signedIn := slices.ContainsFunc(again, func(m string) bool { return sipHeader(m, "Expires") == "120" })
		if ended && signedIn {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("signed out %v and in again %v after 30 s, refused %v", ended, signedIn, reg.Refused())
		}
		time.Sleep(200 * time.Millisecond)
	}
	if refused := reg.Refused(); len(refused) != 0 {
		t.Errorf("the registrar refused: %v", refused)
	}
}

// The same line without the setting stays out: the registrar takes nothing
// but a registration for a block, so the test above proves the form.
func TestAnOrdinaryRegistrationIsRefusedWhereABlockIsExpected(t *testing.T) {
	t.Parallel()
	p, reg := startBulkLine(t, false)
	ctx := p.Context()
	deadline := time.Now().Add(30 * time.Second)
	for len(reg.Refused()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no REGISTER reached the registrar in 30 s")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if got := reg.Refused()[0]; !strings.Contains(got, "no bnc parameter") {
		t.Errorf("refused for %q, want the missing bnc", got)
	}
	if ok, err := p.Carrier.Registered(ctx, carriersim.RegistrationUser); err != nil || ok {
		t.Errorf("the line registered (%v, %v)", ok, err)
	}
}

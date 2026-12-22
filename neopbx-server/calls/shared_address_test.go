//go:build calls

package calls_test

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Two companies have a line each at one provider address, d1's found by the
// address and d2's registered (#2666). While the provider sends the
// registered contact's line parameter back, a call is on the line of its
// number. Without it Asterisk picks one of the two lines by the address,
// whichever number was called: that line's own number rings its company,
// and the other company's number is refused and rings nobody, though both
// lines have a default destination.
func TestACallWithoutItsLineNeverReachesAnotherCompany(t *testing.T) {
	t.Parallel()
	setup := calls.Setup{Extensions: outsideUsers(), Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}}}
	setup.Extensions[0].DepartmentID, setup.Extensions[1].DepartmentID = "d1", "d2"
	ext := func(id string) engine.Ref { return engine.Ref{Kind: engine.DestinationExtension, ID: id} }
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(1): "alice", carriersim.RegistrationDID(1): "bob"})
		r.MultiCompany = true
		r.Departments = map[engine.Ref]string{ext("alice"): "d1", ext("bob"): "d2"}
		r.DepartmentKinds = map[engine.DestinationKind]bool{engine.DestinationExtension: true}
		for id, own := range map[string]struct{ dept, user string }{calls.TrunkAddress: {"d1", "alice"}, calls.TrunkRegistration: {"d2", "bob"}} {
			tr := r.Trunks[id]
			tr.Departments, tr.Default = map[string]int{own.dept: 0}, ext(own.user)
			r.Trunks[id] = tr
		}
		did := r.DIDs[carriersim.RegistrationDID(1)]
		did.DepartmentID = "d2"
		r.DIDs[did.Number] = did
		return r
	}
	p := calls.Start(t, setup)
	ctx := p.WaitRegistered()
	outside, err := p.Carrier.RegisterPhone(ctx, p.Farm, "outside")
	must(t, err)

	// With the line parameter the registered line's number is its company's
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := p.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, p.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	if rec, err := p.WaitEnded(ctx, "c1"); err != nil || rec.TrunkID != calls.TrunkRegistration || rec.Outcome != engine.OutcomeAnswered {
		t.Fatalf("the call with its line: %+v %v", rec, err)
	}

	// Without it, both companies' numbers come over the line Asterisk picks
	var line string
	refused := 0
	for i, c := range []struct{ number, device, trunk string }{
		{carriersim.AddressDID(1), "a1", calls.TrunkAddress},
		{carriersim.RegistrationDID(1), "b1", calls.TrunkRegistration},
	} {
		_, err := p.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, To: c.number, From: "+493023125999",
			Tone: 1200, RingTime: 5 * time.Second})
		must(t, err)
		rec, err := p.WaitEnded(ctx, []string{"c2", "c3"}[i])
		must(t, err)
		if line == "" {
			line = rec.TrunkID
		}
		if rec.TrunkID != line {
			t.Errorf("the calls came over %s and %s", line, rec.TrunkID)
		}
		if rec.TrunkID == c.trunk {
			if len(rec.Legs) < 2 || rec.To.ExtensionID != map[string]string{"a1": "alice", "b1": "bob"}[c.device] {
				t.Errorf("the line's own number %s did not ring its company: %+v", c.number, rec)
			}
			continue
		}
		refused++
		if rec.Outcome != engine.OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated || len(rec.Legs) != 1 {
			t.Errorf("the other company's number %s was not refused: %+v", c.number, rec)
		}
	}
	if refused != 1 {
		t.Errorf("%d of the two calls were refused, want 1", refused)
	}
	p.AssertIdle(ctx)
}

// A line behind an outbound proxy, whose registrar is a SIP domain that
// resolves nowhere, takes the provider's calls that come from the proxy
// without the line parameter (#2656). Asterisk loads the line without a
// warning, or the harness stops at it.
func TestALineBehindAProxyTakesCallsFromTheProxy(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		// No other line may be known by the simulator's address
		cfg.Trunks = slices.DeleteFunc(cfg.Trunks, func(tr astconf.Trunk) bool { return tr.ID != calls.TrunkAddress })
		tr := &cfg.Trunks[0]
		tr.Host, tr.OutboundProxy, tr.OutboundProxyPort = carriersim.ProviderDomain, p.Carrier.IP(), 5060
		// The sandbox has no resolver: this is public DNS's answer for the
		// name, as for a provider's domain without records
		*cfg = astconf.WithTrunkSources(t.Context(), *cfg, func(_ context.Context, name string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
		})
		return nil
	}
	p := calls.Start(t, setup)
	ctx := p.Context()
	outside, err := p.Carrier.RegisterPhone(ctx, p.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	in, err := p.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, p.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	if rec, err := p.WaitEnded(ctx, "c1"); err != nil || rec.TrunkID != calls.TrunkAddress || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v %v", rec, err)
	}
	p.AssertIdle(ctx)
}

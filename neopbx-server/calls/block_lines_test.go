//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
)

// A provider that signs in every block of numbers by itself, as Plusnet
// does with IPfonie Extended, is one line per block (#104): both sign in,
// a call to a number of the second block comes over the second line and
// reaches its extension, and a caller with a number of that block calls out
// over that line, whatever line the rule names first.
func TestEveryBlockOfNumbersHasItsOwnLine(t *testing.T) {
	t.Parallel()
	const second = "block2"
	login := "block-two"
	numbers := []string{carriersim.RegistrationDID(20), carriersim.RegistrationDID(21)}
	setup := calls.Setup{
		Extensions: outsideUsers(),
		Carrier: &carriersim.Options{
			Phones: []carriersim.Phone{{User: "outside"}},
			Provider: &carriersim.ProviderTrunk{User: login, Numbers: numbers,
				CallerIDHeader: "pai", CallerIDFormat: numbering.FormatNational},
		},
	}
	setup.Extensions[0].OutboundCallerID = carriersim.RegistrationDID(1)
	setup.Extensions[1].OutboundCallerID = numbers[1]
	tpl, err := providers.Get("plusnet-ipfonie-extended")
	must(t, err)
	profile, err := tpl.Profile("")
	must(t, err)
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		tr, _, err := tpl.ToTrunk(providers.Inputs{ID: second, Login: login, Password: p.Carrier.ProviderPassword(), Numbers: numbers})
		if err != nil {
			return err
		}
		// The template's line, at the simulator instead of the provider:
		// the same address as the first line's, as at Plusnet, so only the
		// registration tells whose a call is
		tr.Host, tr.Port, tr.FromDomain = p.Carrier.IP(), 5060, p.Carrier.ProviderDomain()
		cfg.Trunks = append(cfg.Trunks, tr)
		return nil
	}
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := calls.SimRouting(p, map[string]string{carriersim.RegistrationDID(1): "alice"})
		r.Trunks[second] = engine.Trunk{ID: second, Name: second, Enabled: true, Inbound: true, Outbound: true,
			MainNumber: numbers[0], Numbers: numbers, Domain: p.Carrier.ProviderDomain(),
			NetworkHeader: profile.NetworkHeader, CallerIDFormat: profile.CallerIDFormat,
			DialFormat: profile.DialFormat, InboundFormat: profile.InboundFormat, InboundSource: profile.InboundSource}
		r.DIDs[numbers[1]] = engine.DID{Number: numbers[1], TrunkID: second, DepartmentID: "d1",
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "bob"}}
		r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkRegistration, second}}}
		return r
	}
	p := calls.Start(t, setup)
	ctx := p.WaitRegistered()
	must(t, p.Carrier.WaitRegistered(ctx, login+"@"+p.Carrier.ProviderDomain()))
	outside, err := p.Carrier.RegisterPhone(ctx, p.Farm, "outside")
	must(t, err)

	for i, c := range []struct{ number, device, trunk string }{
		{carriersim.RegistrationDID(1), "a1", calls.TrunkRegistration},
		{numbers[1], "b1", second},
	} {
		out, err := outside.Dial(ctx, c.number)
		must(t, err)
		in, err := p.Phone(c.device).WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, p.Phone(c.device).Tone()))
		must(t, in.HearsOnly(ctx, outside.Tone()))
		must(t, out.Hangup(ctx))
		rec, err := p.WaitEnded(ctx, []string{"c1", "c2"}[i])
		must(t, err)
		if rec.DID != c.number || rec.TrunkID != c.trunk || rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("the call to %s: number %s over %q, %s; want it over %q", c.number, rec.DID, rec.TrunkID, rec.Outcome, c.trunk)
		}
	}

	// Plusnet takes the caller's number in the national form
	for _, c := range []struct {
		device, number string
		trunk          carriersim.Trunk
	}{
		{"a1", carriersim.RegistrationDID(1), carriersim.Registration},
		{"b1", carriersim.National(numbers[1]), carriersim.Provider},
	} {
		out, err := p.Phone(c.device).Dial(ctx, carriersim.National(p.Carrier.Phones()[0].Number))
		must(t, err)
		in, err := outside.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, outside.Tone()))
		must(t, in.HearsOnly(ctx, p.Phone(c.device).Tone()))
		sim, err := p.Carrier.WaitRecord(p.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" && r.Trunk == c.trunk })
		must(t, err)
		if sim.CallerNumber != c.number {
			t.Errorf("%s: the provider saw %s on the %s line, want %s", c.device, sim.CallerNumber, sim.Trunk, c.number)
		}
		if c.trunk == carriersim.Provider && sim.CallerID != "accepted" {
			t.Errorf("the provider did not take the caller ID %s", sim.PAI)
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	p.AssertIdle(ctx)
}

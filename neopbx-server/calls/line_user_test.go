//go:build calls

package calls_test

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// What a provider that takes only the line's own user in From (easybell)
// receives (#3220): that user on every call, an emergency call too, with the
// number shown in the display name, P-Asserted-Identity and
// P-Preferred-Identity. A hidden call names no number outside of a header
// marked private.
func TestWhatALineThatNamesItselfInFromReceives(t *testing.T) {
	t.Parallel()
	const login = "fernhill"
	for _, tc := range []struct {
		name       string
		signs, pai bool // the template sets the From user; it sends P-Asserted-Identity
		hiddenFrom string
	}{
		{"the line signs its calls", true, true, `"Anonymous" <sip:` + login + "@"},
		{"a separate sign-in name", false, true, `"Anonymous" <sip:anonymous@`},
		{"no identity header", false, false, `"Anonymous" <sip:anonymous@`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			setup := outsideSetup(func(r *engine.Routing) {
				for id, tr := range r.Trunks {
					tr.LineUser, tr.LineUserHides, tr.NetworkHeader = login, tc.signs, ""
					if tc.pai {
						tr.NetworkHeader = "pai"
					}
					r.Trunks[id] = tr
				}
			})
			setup.EmergencyCallerID = serverEmergencyCallerID
			setup.Configure = lineInFrom(login, tc.pai)
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			far := carriersim.National(carriersim.ToneNumber(phonefarm.Tones[5]))
			for _, dial := range []string{far, "#31#" + far, "112"} {
				out, err := pbx.Phone("a1").Dial(ctx, dial)
				must(t, err)
				must(t, out.WaitAnswered(ctx))
				sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" && r.EndedAt.IsZero() })
				must(t, err)
				t.Logf("%s: From %q PAI %q PPI %q Privacy %q", dial, sim.FromHeader, sim.PAI, sim.PPI, sim.Privacy)
				number := carriersim.AddressDID(1)
				if sim.Trunk == carriersim.Registration {
					number = carriersim.RegistrationDID(1)
				}
				if dial == "112" {
					number = serverEmergencyCallerID
				}
				if strings.HasPrefix(dial, "#31#") {
					if !strings.HasPrefix(strings.ReplaceAll(sim.FromHeader, `\"`, `"`), tc.hiddenFrom) || strings.Contains(sim.FromHeader+sim.PPI, number) {
						t.Errorf("hidden: From %q, P-Preferred-Identity %q", sim.FromHeader, sim.PPI)
					}
					if tc.pai != strings.Contains(sim.PAI, number) || tc.pai != (sim.Privacy == "id") {
						t.Errorf("hidden: P-Asserted-Identity %q, Privacy %q", sim.PAI, sim.Privacy)
					}
				} else {
					namesTheLine(t, dial, sim, login, number)
				}
				must(t, out.Hangup(ctx))
				pbx.AssertIdle(ctx)
			}
		})
	}
}

// With the engine down an emergency call names the line in the same way, on the
// first line of the route and on the next one.
func TestFailsafeEmergencyCallNamesTheLineInFrom(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions:        failsafeUsers(),
		Carrier:           &carriersim.Options{},
		EmergencyCallerID: serverEmergencyCallerID,
		NoEngine:          true,
		Configure:         lineInFrom("fernhill", true),
	})
	ctx := pbx.Context()
	for _, dial := range []string{"110", "#31#112"} {
		out, err := pbx.Phone("b1").Dial(ctx, dial)
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() && r.Answered() && r.EndedAt.IsZero() })
		must(t, err)
		namesTheLine(t, dial, rec, "fernhill", serverEmergencyCallerID)
		must(t, out.Hangup(ctx))
		pbx.AssertIdle(ctx)
	}
}

// lineInFrom makes every line one that names login in From.
func lineInFrom(login string, pai bool) func(*calls.PBX, *astconf.Config) error {
	return func(_ *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Trunks {
			cfg.Trunks[i].FromUser, cfg.Trunks[i].SendPAI, cfg.Trunks[i].LineInFrom = login, pai, true
		}
		return nil
	}
}

// namesTheLine checks a shown call: the line in From and the number, once,
// everywhere the provider may read it.
func namesTheLine(t *testing.T, dial string, r carriersim.Record, login, number string) {
	t.Helper()
	name, uri, _ := strings.Cut(r.FromHeader, "<")
	if !strings.HasPrefix(uri, "sip:"+login+"@") || !strings.Contains(name, number) || r.Privacy != "" {
		t.Errorf("%s: From %q, Privacy %q; want %s beside %s", dial, r.FromHeader, r.Privacy, number, login)
	}
	for header, got := range map[string]string{"P-Asserted-Identity": r.PAI, "P-Preferred-Identity": r.PPI} {
		if !strings.HasPrefix(got, "<sip:"+number+"@") || strings.Count(got, "sip:") != 1 {
			t.Errorf("%s: %s %q, want %s", dial, header, got, number)
		}
	}
}

// With the engine down, a call that goes on to the fallback number names the
// line too. The caller's number is beside it, and a caller who hides it is named
// nowhere.
func TestFailsafeFallbackCallNamesTheLineInFrom(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "mobile"}}},
		NoEngine:   true,
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.InboundFallback = astconf.InboundFallback{Number: carriersim.PhoneNumber(1), TrunkID: calls.TrunkAddress, Mark: "40718263955104827361", RingSeconds: 40}
			return lineInFrom("fernhill", true)(p, cfg)
		},
	})
	ctx := pbx.Context()
	mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "mobile")
	must(t, err)
	caller := carriersim.PhoneNumber(2)
	for _, hidden := range []bool{false, true} {
		key, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{From: caller, Anonymous: hidden, Trunk: carriersim.Address, To: carriersim.AddressDID(0), Tone: carriersim.EmergencyTone})
		must(t, err)
		in, err := mobile.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Source == "pbx" && r.EndedAt.IsZero() })
		must(t, err)
		if !hidden {
			namesTheLine(t, "fallback", rec, "fernhill", caller)
		} else if !strings.Contains(rec.FromHeader, "<sip:fernhill@") || strings.Contains(rec.FromHeader+rec.PAI+rec.PPI, caller[len(caller)-8:]) {
			t.Errorf("a hidden caller: From %q, P-Asserted-Identity %q, P-Preferred-Identity %q", rec.FromHeader, rec.PAI, rec.PPI)
		}
		must(t, pbx.Carrier.Hangup(ctx, key))
		must(t, in.WaitEnded(ctx))
		pbx.AssertIdle(ctx)
	}
}

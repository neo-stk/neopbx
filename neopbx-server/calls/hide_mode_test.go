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

// What the line receives for a hidden call (#31#), per kind of provider
// template (P161 (2)): the identity header it reads keeps the real number,
// marked private, and From is anonymous only where the provider takes that.
func TestWhatTheLineReceivesForAHiddenCall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		header, mode  string
		anonymousFrom bool
	}{
		{"P-Asserted-Identity, anonymous From", "pai", engine.HideAnonymousFrom, true},
		{"P-Preferred-Identity, anonymous From", "ppi", engine.HideAnonymousFrom, true},
		{"P-Asserted-Identity, real From with Privacy", "pai", engine.HidePrivacy, false},
		{"P-Preferred-Identity, real From with Privacy", "ppi", engine.HidePrivacy, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			setup := outsideSetup(func(r *engine.Routing) {
				for id, tr := range r.Trunks {
					tr.NetworkHeader, tr.HideMode = tc.header, tc.mode
					r.Trunks[id] = tr
				}
			})
			setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
				for i := range cfg.Trunks {
					cfg.Trunks[i].SendPAI = tc.header == "pai"
				}
				return nil
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			tone := phonefarm.Tones[5]
			out, err := pbx.Phone("a1").Dial(ctx, "#31#"+carriersim.National(carriersim.ToneNumber(tone)))
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			sim, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Source == "pbx" })
			must(t, err)
			number := carriersim.AddressDID(1)
			if sim.Trunk == carriersim.Registration {
				number = carriersim.RegistrationDID(1)
			}
			identity := sim.PAI
			if tc.header == "ppi" {
				identity = sim.PPI
				if sim.PAI != "" {
					t.Errorf("a P-Preferred-Identity line got P-Asserted-Identity %q", sim.PAI)
				}
			}
			if !strings.Contains(identity, number) {
				t.Errorf("the identity header %q does not carry the real number %s", identity, number)
			}
			if !strings.Contains(sim.Privacy, "id") {
				t.Errorf("Privacy %q, want id", sim.Privacy)
			}
			fromAnonymous := strings.Contains(strings.ToLower(sim.FromHeader), "anonymous") && !strings.Contains(sim.FromHeader, number)
			if fromAnonymous != tc.anonymousFrom {
				t.Errorf("From %q: anonymous %v, want %v", sim.FromHeader, fromAnonymous, tc.anonymousFrom)
			}
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if !rec.Anonymous || rec.CallerIDPresented != "anonymous" {
				t.Errorf("record %+v", rec)
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// A line whose provider has no way to hide a number is not used for a
// hidden call: with no other line, the call is refused and the line never
// sees it; a call that shows the number goes out on it.
func TestALineThatCannotHideNeverSeesAHiddenCall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) {
		for id, tr := range r.Trunks {
			tr.HideMode = engine.HideNone
			r.Trunks[id] = tr
		}
	}))
	ctx := pbx.WaitRegistered()
	tone := phonefarm.Tones[5]
	out, err := pbx.Phone("a1").Dial(ctx, "#31#"+carriersim.National(carriersim.ToneNumber(tone)))
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeCannotHide {
		t.Errorf("outcome %q, want %q", rec.Outcome, engine.OutcomeCannotHide)
	}
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	for _, r := range recs {
		if r.Source == "pbx" {
			t.Errorf("the line got the hidden call: %+v", r)
		}
	}
	shown, err := pbx.Phone("a1").Dial(ctx, carriersim.National(carriersim.ToneNumber(tone)))
	must(t, err)
	must(t, shown.WaitAnswered(ctx))
	must(t, shown.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

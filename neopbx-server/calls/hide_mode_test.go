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
// template (P161 (2), P161a (1)). An identity header with the real number,
// marked private, goes out where Asterisk sends P-Asserted-Identity or the
// template says the provider hides on Privacy: id; a P-Preferred-Identity
// line whose template says nothing gets only the anonymous From. From is
// anonymous only where the provider takes that.
func TestWhatTheLineReceivesForAHiddenCall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		header, mode  string
		onPrivacy     bool
		wantIdentity  bool
		wantPrivacy   bool
		anonymousFrom bool
	}{
		{"P-Asserted-Identity, anonymous From", "pai", engine.HideAnonymousFrom, false, true, true, true},
		{"P-Preferred-Identity, anonymous From, template says Privacy", "ppi", engine.HideAnonymousFrom, true, true, true, true},
		{"P-Preferred-Identity, anonymous From, template silent", "ppi", engine.HideAnonymousFrom, false, false, false, true},
		{"P-Asserted-Identity, real From with Privacy", "pai", engine.HidePrivacy, true, true, true, false},
		{"P-Preferred-Identity, real From with Privacy", "ppi", engine.HidePrivacy, true, true, true, false},
		{"no identity header, real From with Privacy", "", engine.HidePrivacy, true, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			setup := outsideSetup(func(r *engine.Routing) {
				for id, tr := range r.Trunks {
					tr.NetworkHeader, tr.HideMode, tr.HidesOnPrivacy = tc.header, tc.mode, tc.onPrivacy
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
			sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
			must(t, err)
			number := carriersim.AddressDID(1)
			if sim.Trunk == carriersim.Registration {
				number = carriersim.RegistrationDID(1)
			}
			if tc.header != "pai" && sim.PAI != "" {
				t.Errorf("a line that does not read P-Asserted-Identity got %q", sim.PAI)
			}
			if tc.header != "ppi" && sim.PPI != "" {
				t.Errorf("a line that does not read P-Preferred-Identity got %q", sim.PPI)
			}
			identity := sim.PAI + sim.PPI
			if got := strings.Contains(identity, number); got != tc.wantIdentity {
				t.Errorf("identity header %q carries the real number %s: %v, want %v", identity, number, got, tc.wantIdentity)
			}
			if got := strings.Contains(sim.Privacy, "id"); got != tc.wantPrivacy {
				t.Errorf("Privacy %q: id %v, want %v", sim.Privacy, got, tc.wantPrivacy)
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

// An emergency call with #31# on a line that hides with the real number in
// From and no identity header (TNG) goes out with the number and no
// Privacy header (#1947 review).
func TestAnEmergencyCallOnAPrivacyLineWithoutIdentityHeaderShowsTheNumber(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(func(r *engine.Routing) {
		for id, tr := range r.Trunks {
			tr.NetworkHeader, tr.HideMode, tr.HidesOnPrivacy = "", engine.HidePrivacy, true
			r.Trunks[id] = tr
		}
	})
	setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Trunks {
			cfg.Trunks[i].SendPAI = false
		}
		return nil
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	out, err := pbx.Phone("a1").Dial(ctx, "#31#112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if !sim.Emergency() || sim.Privacy != "" || strings.Contains(strings.ToLower(sim.FromHeader), "anonymous") {
		t.Errorf("the emergency call went out hidden: From %q, Privacy %q, emergency %v", sim.FromHeader, sim.Privacy, sim.Emergency())
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Anonymous {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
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
	for _, r := range waitRecords(t, pbx, placedCalls(0, "")) {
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

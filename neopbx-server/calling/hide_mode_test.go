package calling

import (
	"context"
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
)

// A line's way to hide a number comes from its provider's template (P161
// (2)): an anonymous From where the provider takes one, else the real
// number with Privacy: id, else none.
func TestALinesWayToHideComesFromItsTemplate(t *testing.T) {
	for id, want := range map[string]string{
		"telekom-companyflex":  engine.HideAnonymousFrom, // anonymous From and Privacy: id
		"sipgate-trunking":     engine.HideAnonymousFrom, // no anonymous_from given: the default
		"mnet-sip-trunk-basic": engine.HidePrivacy,       // "The From URI must retain the assigned extension number"
		"tng-voip":             engine.HidePrivacy,       // "an anonymous From is not allowed"
	} {
		tmpl, err := providers.Get(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		p, err := tmpl.Profile("")
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if got := hideMode(p); got != want {
			t.Errorf("%s: hide mode %q, want %q", id, got, want)
		}
	}
	if got := hideMode(providers.Profile{}); got != engine.HideNone {
		t.Errorf("a provider with neither Privacy: id nor an anonymous From: %q, want none", got)
	}
}

// A line hides on Privacy: id only where its template's CLIR says so; a
// template without CLIR, and a line set up by hand, say nothing about it
// (P161a (1)).
func TestOnlyATemplateThatSaysSoHidesOnPrivacy(t *testing.T) {
	for id, want := range map[string]bool{
		"comin-sip-trunk":      true,  // privacy: id, P-Preferred-Identity
		"sipgate-trunking":     true,  // privacy: id, P-Preferred-Identity
		"mnet-sip-trunk-basic": true,  // privacy: id, real From
		"tng-voip":             true,  // privacy: id, real From
		"a1-sip":               false, // P-Preferred-Identity, no CLIR
		"messagenet-voip":      false, // "the number shown" in P-Preferred-Identity, no CLIR
		"toplink-xpress":       false, // P-Preferred-Identity, no CLIR
	} {
		tmpl, err := providers.Get(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		p, err := tmpl.Profile("")
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if p.HidesOnPrivacy != want {
			t.Errorf("%s: hides on Privacy %v, want %v", id, p.HidesOnPrivacy, want)
		}
	}
	if providers.GenericProfile("ppi", "").HidesOnPrivacy {
		t.Error("a line set up by hand hides on Privacy, but nothing says its provider does")
	}
}

// The directory hands the engine each line's way to hide from its template:
// sipgate hides on Privacy: id, A1's template says nothing, M-net needs the
// real number in From, and a line set up by hand says nothing (P161a (1)).
func TestTheDirectoryGivesEachLineItsWayToHide(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ids := map[string]int64{}
		f.tx(func(tx *store.Tx) error {
			for name, tr := range map[string]Trunk{
				"sipgate": {TemplateID: "sipgate-trunking", Inputs: TrunkInputs{Login: "3023125"}},
				"a1":      {TemplateID: "a1-sip"},
				"mnet":    {TemplateID: "mnet-sip-trunk-basic", Transport: "udp", Inputs: TrunkInputs{Login: "3023125"}},
				"hand": {TemplateID: GenericTemplate, Transport: "udp",
					Settings: GenericSettings{Mode: "address", Host: "192.0.2.20", Port: 5060, FromUser: "3023125", CallerIDMode: "ppi"}},
			} {
				tr.Name, tr.Enabled, tr.Inbound, tr.Outbound, tr.MainNumber = name, true, true, true, "+493023125000"
				password := "test-only-trunk-password"
				if tr.TemplateID == GenericTemplate {
					password = "" // an address line signs in with nothing
				}
				id, err := f.s.CreateTrunk(f.ctx, tx, tr, password)
				if err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
				ids[name] = id
			}
			return nil
		})
		r, err := f.s.Directory().Routing(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]struct {
			mode      string
			onPrivacy bool
		}{
			"sipgate": {engine.HideAnonymousFrom, true},
			"a1":      {engine.HideAnonymousFrom, false},
			"mnet":    {engine.HidePrivacy, true},
			"hand":    {engine.HideAnonymousFrom, false},
		} {
			tr := r.Trunks[idText(ids[name])]
			if tr.HideMode != want.mode || tr.HidesOnPrivacy != want.onPrivacy {
				t.Errorf("%s: hide mode %q, hides on Privacy %v; want %q, %v", name, tr.HideMode, tr.HidesOnPrivacy, want.mode, want.onPrivacy)
			}
		}
	})
}

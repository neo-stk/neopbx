package calling

import (
	"testing"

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

package engine

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Only the leg of the caller who came in counts: a leg this server dialled that
// became the call's first (a call moved out, a takeover) is a number somebody
// typed, and is never shown (#3188).
func TestShowCallerTakesOnlyTheCallersOwnLeg(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	r := &Routing{Plan: plan, ForwardedCaller: true, Trunks: map[string]Trunk{"1": {ID: "1", ForeignNumbers: true}}}
	for role, want := range map[LegRole]string{RoleCaller: "+494066969123", RoleCallee: ""} {
		l := &Leg{Role: role, Trunk: "1", e164: "+494066969123"}
		c := &Call{caller: l, legs: []*Leg{l}, rec: CallRecord{Direction: DirectionInbound}}
		d := Decision{Kind: DecideOutbound, Trunks: []TrunkChoice{{TrunkID: "1", CallerID: "+493023125000", CallerIDE164: "+493023125000"}}}
		c.ShowCaller(r, &d, Extension{})
		if d.Trunks[0].ShownE164 != want {
			t.Errorf("a first leg that is the %s shows %q, want %q", role, d.Trunks[0].ShownE164, want)
		}
	}
}

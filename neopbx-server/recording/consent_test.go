package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// twoCallers routes two numbers of the fake provider to extension 1.
func twoCallers(t *testing.T) func(*engine.Config) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	to := engine.Ref{Kind: engine.DestinationExtension, ID: "1"}
	r := &engine.Routing{Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
			Numbers: []string{"+493023125001", "+493023125002"}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{
			"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "10", Destination: to},
			"+493023125002": {Number: "+493023125002", TrunkID: "1", DepartmentID: "10", Destination: to},
		}}
	return func(cfg *engine.Config) { cfg.Routing = engine.StaticRouting{R: r} }
}

// yesOn sets what the caller of a call said in a call flow.
func (h *harness) yesOn(callID, answer string) {
	h.t.Helper()
	h.settle()
	if err := h.eng.WithCall(h.t.Context(), callID, func(call *engine.Call) error {
		call.SetValue(engine.ValueRecording, answer)
		return nil
	}); err != nil {
		h.t.Fatal(err)
	}
}

// A caller's yes covers the people who were on the call when it was given
// (P139). Two callers from outside reach the same person; the first said
// yes. When the person joins or merges the two calls, the joined call is
// recorded again only when the second caller said yes in their own call or
// a rule records them without asking.
func TestAYesCoversOnlyThePeopleItWasGivenBy(t *testing.T) {
	for _, tc := range []struct {
		name          string
		secondSaidYes bool
		rule          bool
		merge         bool
		want          string // the reason of the recording after the join, "" for none
	}{
		{name: "both said yes", secondSaidYes: true, want: ReasonFlow},
		{name: "only the first said yes", want: ""},
		{name: "only the first said yes, a rule records", rule: true, want: ReasonRule},
		{name: "merge, only the first said yes", merge: true, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rules []Rule
			if tc.rule {
				rules = []Rule{serverRule(ModeAlways)}
			}
			h := newEngineHarness(t, rules, twoCallers(t), func(s *Settings) { s.Stereo = false })
			x := h.ext("1", "201", "10")
			a1 := h.phone(x, "a1", fake.Behaviour{})
			a2 := h.phone(x, "a2", fake.Behaviour{})
			carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
			carrier.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
			h.yesOn("c1", "yes")
			h.settle()
			a1.Answer()
			h.advance(3 * time.Second)
			a1.Hold()
			carrier.CallIn("03023125002", asterisk.Party{Number: "03023125951"}, nil)
			if tc.secondSaidYes {
				h.yesOn("c2", "yes")
			}
			h.settle()
			a2.Answer()
			h.advance(3 * time.Second)
			joinedAt := h.clk.Now()
			var err error
			if tc.merge {
				err = h.eng.Merge(t.Context(), "c1", "c2", "1")
				a1.Resume()
			} else {
				err = h.eng.JoinCalls(t.Context(), "c1", "c2", "1")
			}
			if err != nil {
				t.Fatal(err)
			}
			h.advance(5 * time.Second)
			// What records the joined call: the recordings of c1 that
			// started at the join or later
			got := ""
			for _, row := range h.recordings() {
				if row.CallID == "c1" && !row.StartedAt.Before(joinedAt) {
					got = row.Reason
				}
			}
			if got != tc.want {
				t.Errorf("after the join the call is recorded by %q, want %q", got, tc.want)
			}
			carrier.HangUp()
			h.advance(40 * time.Second)
		})
	}
}

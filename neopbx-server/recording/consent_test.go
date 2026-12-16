package recording

import (
	"slices"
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
			// Each recording a yes started names whose yes it rests on (#1770)
			for _, row := range h.recordings() {
				var want []string
				switch {
				case row.Reason != ReasonFlow:
				case row.CallID == "c2":
					want = []string{"+493023125951"}
				case row.StartedAt.Before(joinedAt):
					want = []string{"+493023125950"}
				default:
					want = []string{"+493023125950", "+493023125951"}
				}
				if !slices.Equal(row.ConsentNumbers, want) {
					t.Errorf("recording %s (%s) rests on the yes of %q, want %q", row.ID, row.Reason, row.ConsentNumbers, want)
				}
			}
			carrier.HangUp()
			h.advance(40 * time.Second)
		})
	}
}

// A yes does not follow a call to a phone number (P139): when the person
// who answered moves the call to a number, whoever answers there was not
// asked, and the recording the yes started ends at the move. A rule that
// records without asking records on; a move to one's own device keeps the
// recording.
func TestAYesDoesNotCoverWhoeverAnswersAMovedCall(t *testing.T) {
	for _, tc := range []struct {
		name, to string
		rule     bool
		want     string // the reason of the recording after the move, "" for none
	}{
		{name: "to a number", to: "+493023125100", want: ""},
		{name: "to a number, a rule records", to: "+493023125100", rule: true, want: ReasonRule},
		{name: "to one's own device", to: "b2", want: ReasonFlow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rules []Rule
			if tc.rule {
				rules = []Rule{serverRule(ModeAlways)}
			}
			plan, err := numbering.Get("DE")
			if err != nil {
				t.Fatal(err)
			}
			routing := &engine.Routing{Plan: plan,
				Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
					MainNumber: "+493023125001", Numbers: []string{"+493023125001"}, Domain: "carrier.example", NetworkHeader: "pai",
					CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational,
					InboundSource: "request_uri"}},
				Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
				DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "10",
					Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "2"}}},
			}
			h := newEngineHarness(t, rules, func(cfg *engine.Config) { cfg.Routing = engine.StaticRouting{R: routing} },
				func(s *Settings) { s.Stereo = false })
			b := h.ext("2", "202", "10")
			b1 := h.phone(b, "b1", fake.Behaviour{})
			b2 := h.phone(b, "b2", fake.Behaviour{})
			carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
			carrier.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
			h.yesOn("c1", "yes")
			h.settle()
			b1.Answer()
			h.advance(3 * time.Second)
			if rows := h.recordings(); len(rows) != 1 || rows[0].Reason != ReasonFlow {
				t.Fatalf("the caller's yes did not record the call: %+v", rows)
			}
			req := engine.MoveRequest{CallID: "c1", ExtensionID: "2", DeviceID: tc.to}
			if tc.to != "b2" {
				req = engine.MoveRequest{CallID: "c1", ExtensionID: "2", Number: tc.to}
			}
			if _, err := h.eng.MoveCall(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if tc.to == "b2" {
				b2.Answer()
			} else {
				carrier.Answer()
			}
			movedAt := h.clk.Now()
			h.advance(5 * time.Second)
			spans := h.segments("c1", "recording")
			got := ""
			for _, row := range h.recordings() {
				if !row.StartedAt.Before(movedAt) {
					got = row.Reason
				}
			}
			if tc.want == ReasonFlow {
				// The same recording goes on
				if len(spans) != 1 || !spans[0].EndedAt.IsZero() {
					t.Errorf("the recording did not go on after a move to one's own device: %+v", spans)
				}
			} else if !spans[0].EndedAt.Equal(movedAt) || got != tc.want {
				t.Errorf("after the move: first recording ended %v (move at %v), then recorded by %q, want %q",
					spans[0].EndedAt, movedAt, got, tc.want)
			}
			carrier.HangUp()
			h.advance(40 * time.Second)
		})
	}
}

// The person who said yes is covered on their own devices only: when they
// move the call to a phone number, whoever answers there was not asked.
func TestAYesDoesNotFollowItsGiverToAPhoneNumber(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Outbound: true,
			MainNumber: "+493023125001", Numbers: []string{"+493023125001"}, Domain: "carrier.example", NetworkHeader: "pai",
			CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164}},
		Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
	}
	h := newEngineHarness(t, nil, func(cfg *engine.Config) { cfg.Routing = engine.StaticRouting{R: routing} },
		func(s *Settings) { s.Stereo = false })
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	mobile := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	a1.Dial("202")
	h.flowAnswer("yes", engine.Ref{})
	h.advance(3 * time.Second)
	if rows := h.recordings(); len(rows) != 1 || rows[0].Reason != ReasonFlow {
		t.Fatalf("the caller's yes did not record the call: %+v", rows)
	}
	if _, err := h.eng.MoveCall(t.Context(), engine.MoveRequest{CallID: "c1", ExtensionID: "1", Number: "+493023125100"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	mobile.Answer()
	movedAt := h.clk.Now()
	h.advance(5 * time.Second)
	spans := h.segments("c1", "recording")
	if len(spans) != 1 || !spans[0].EndedAt.Equal(movedAt) {
		t.Errorf("the recording went on after its giver moved the call to a number: %+v", spans)
	}
	mobile.HangUp()
	h.advance(40 * time.Second)
}

// A yes covers only who gave it, also at the first answer: when the call
// a caller said yes on is answered first by someone outside (a number
// the flow or the person dials out to), the yes records nobody, and the
// rules decide as on a call without one (P139).
func TestAYesDoesNotRecordAnOutsidePersonWhoAnswersFirst(t *testing.T) {
	for _, rule := range []string{"none", "always"} {
		t.Run(rule, func(t *testing.T) {
			var rules []Rule
			if rule == "always" {
				rules = []Rule{serverRule(ModeAlways)}
			}
			s := &stopFailer{}
			h := newEngineHarness(t, rules, withEmergency(t, s), func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			outside := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("+493023125100")
			h.yesOn("c1", "yes")
			h.advance(5 * time.Second)
			if !caller.TalksTo(outside) {
				t.Fatal("the call to the outside number is not answered")
			}
			rows := h.recordings()
			switch {
			case rule == "none" && len(rows) != 0:
				t.Errorf("the caller's yes recorded the person outside: %+v", rows)
			case rule == "always" && (len(rows) != 1 || rows[0].Reason != ReasonRule):
				t.Errorf("the rule did not decide: %+v", rows)
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

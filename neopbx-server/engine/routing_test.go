package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The numbers come from the Bundesnetzagentur's ranges for made-up
// numbers (decision P24): Berlin +49 30 23125 xxx and Hamburg +49 40
// 66969 xxx.

// routingHarness is the engine on the fake with two trunks, a DID per
// extension and one outbound rule that tries both trunks.
type routingHarness struct {
	*harness
	r                  *Routing
	alice, bob         Extension
	a1, a2, b1         *fake.Phone
	carrierA, carrierB *fake.Phone
}

func germany(t *testing.T) *numbering.Plan {
	t.Helper()
	p, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newRoutingHarness(t *testing.T, change ...func(*Routing)) *routingHarness {
	t.Helper()
	return newRoutingHarnessWith(t, nil, change...)
}

// newRoutingHarnessWith is newRoutingHarness with cfg adjusting the
// engine's config first.
func newRoutingHarnessWith(t *testing.T, cfg func(*Config), change ...func(*Routing)) *routingHarness {
	t.Helper()
	r := &Routing{
		Plan: germany(t),
		Trunks: map[string]Trunk{
			"1": {ID: "1", Name: "Carrier A", Enabled: true, Inbound: true, Outbound: true, MainNumber: "+493023125000",
				Numbers: []string{"+493023125000", "+493023125001", "+493023125002"}, Domain: "carrier-a.example",
				NetworkHeader: "pai", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164,
				InboundFormat: numbering.FormatNational, InboundSource: "request_uri"},
			"2": {ID: "2", Name: "Carrier B", Enabled: true, Inbound: true, Outbound: true, MainNumber: "+494066969000",
				Numbers: []string{"+494066969002"}, Domain: "carrier-b.example", NetworkHeader: "ppi", CallerIDFormat: numbering.FormatNational,
				DialFormat: numbering.FormatNational, InboundFormat: numbering.FormatE164, InboundSource: "to"},
		},
		DIDs: map[string]DID{
			"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}},
			"+493023125002": {Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "bob"}},
			"+494066969002": {Number: "+494066969002", TrunkID: "2", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "bob"}},
		},
		Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1", "2"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	for _, fn := range change {
		fn(r)
	}
	h := &routingHarness{harness: newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		if cfg != nil {
			cfg(c)
		}
	}), r: r}
	h.alice = Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1", OutboundCallerID: "+493023125001"}
	h.bob = Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(h.alice)
	h.dir.AddExtension(h.bob)
	h.a1 = h.device(h.alice, "a1", fake.Behaviour{})
	h.a2 = h.device(h.alice, "a2", fake.Behaviour{})
	h.b1 = h.device(h.bob, "b1", fake.Behaviour{})
	h.carrierA = h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	h.carrierB = h.ast.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	return h
}

func TestInboundCallToADIDRingsTheExtensionsDevices(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Hamburg"}, nil)
	h.settle()
	if !h.a1.Ringing() || !h.a2.Ringing() || h.b1.Ringing() {
		t.Fatalf("ringing: a1 %v a2 %v b1 %v", h.a1.Ringing(), h.a2.Ringing(), h.b1.Ringing())
	}
	// Phones show the caller in the national form, which they can dial
	// back.
	if got := h.a1.ShownCaller(); got.Number != "04066969123" {
		t.Errorf("a1 shows %+v", got)
	}
	h.a2.Answer()
	h.advance(time.Second)
	if !h.a2.TalksTo(h.carrierA) || h.a1.Ringing() {
		t.Fatal("a2 does not talk to the caller, or a1 still rings")
	}
	h.carrierA.HangUp()
	h.settle()
	rec := h.call("c1")
	if rec.Direction != DirectionInbound || rec.DID != "+493023125001" || rec.TrunkID != "1" || rec.DepartmentID != "d1" ||
		rec.From.Number != "+494066969123" || rec.CallerIDReceived != "04066969123" || rec.Anonymous ||
		rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a2" || rec.To.ExtensionID != "alice" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestInboundRulesPickByTheCallersNumber(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Inbound = []InboundRule{
			{ID: "i1", DID: "+493023125001", Pattern: "+4940*", Destination: Ref{Kind: DestinationExtension, ID: "bob"}},
		}
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.b1.Ringing() || h.a1.Ringing() {
		t.Fatal("the rule for Hamburg callers did not send the call to Bob")
	}
	h.carrierA.HangUp()
	h.settle()
	if recs := h.journal.All(); len(recs) != 1 || recs[0].InboundRuleID != "i1" {
		t.Fatalf("the journal does not name the rule that took the call: %+v", recs)
	}
	// A Berlin caller takes the DID's own destination.
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatal("a caller the rule does not match did not reach Alice")
	}
	h.carrierA.HangUp()
	h.settle()
	if recs := h.journal.All(); len(recs) != 2 || recs[1].InboundRuleID != "" {
		t.Fatalf("the journal names a rule for a call no rule took: %+v", recs)
	}
	h.assertClean()
}

// A rule's caller pattern written in national or international form picks
// the same callers as its E.164 form, as a block's does (#1944).
func TestInboundRulesReadThePatternInAnyForm(t *testing.T) {
	for _, pattern := range []string{"040*", "004940*", "04066969123"} {
		t.Run(pattern, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Inbound = []InboundRule{{ID: "i1", DID: "+493023125001", Pattern: pattern, Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
			})
			h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			if !h.b1.Ringing() || h.a1.Ringing() {
				t.Fatalf("the rule %s did not send the Hamburg caller to Bob", pattern)
			}
			h.carrierA.HangUp()
			h.settle()
			h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
			h.settle()
			if !h.a1.Ringing() || h.b1.Ringing() {
				t.Fatalf("the rule %s took a Berlin caller", pattern)
			}
			h.carrierA.HangUp()
			h.assertClean()
		})
	}
}

func TestInboundRulesAreTriedInOrder(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.Destination = Ref{}
		r.DIDs[d.Number] = d
		r.Inbound = []InboundRule{
			{ID: "i1", DID: "+493023125001", Pattern: "+4940*", Destination: Ref{Kind: DestinationExtension, ID: "bob"}},
			{ID: "i2", DID: "+493023125001", Pattern: "*", Destination: Ref{Kind: DestinationExtension, ID: "alice"}},
		}
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.b1.Ringing() || h.a1.Ringing() {
		t.Fatal("the earlier matching rule did not beat the later catch-all rule")
	}
	h.carrierA.HangUp()
	h.assertClean()

	// A closed rule without an alternate destination falls through to the next rule in order.
	r := &Routing{
		Inbound: []InboundRule{
			{ID: "i1", DID: "+493023125001", Pattern: "*", Destination: Ref{Kind: DestinationExtension, ID: "bob"},
				Hours: Hours{Schedule: "closed-no-alt"}},
			{ID: "i2", DID: "+493023125001", Pattern: "*", Destination: Ref{Kind: DestinationExtension, ID: "alice"}},
		},
	}
	got, rule := r.InboundDestination(
		Trunk{ID: "1"},
		DID{Number: "+493023125001", TrunkID: "1"},
		true,
		func(string) bool { return true },
		func(hr Hours) (HoursState, Ref) {
			if hr.Schedule == "closed-no-alt" {
				return HoursClosed, Ref{}
			}
			return HoursOpen, Ref{}
		},
	)
	if got != (Ref{Kind: DestinationExtension, ID: "alice"}) {
		t.Fatalf("closed rule without alternate destination chose %+v, want alice", got)
	}
	if rule != "i2" {
		t.Fatalf("the rule that took the call is %q, want i2", rule)
	}
}

// A DID without a destination of its own still follows its rules; the
// callers no rule takes go to the trunk's default destination.
func TestInboundRulesOfADIDWithoutADestination(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.Destination = Ref{}
		r.DIDs[d.Number] = d
		r.Inbound = []InboundRule{
			{ID: "i1", DID: "+493023125001", Pattern: "+4940*", Destination: Ref{Kind: DestinationExtension, ID: "bob"}},
		}
		t := r.Trunks["1"]
		t.Default = Ref{Kind: DestinationExtension, ID: "alice"}
		r.Trunks["1"] = t
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.b1.Ringing() || h.a1.Ringing() {
		t.Fatal("the rule of a DID without a destination did not send the call to Bob")
	}
	h.carrierA.HangUp()
	h.settle()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatal("a caller no rule takes did not reach the trunk's default")
	}
	h.carrierA.HangUp()
	h.assertClean()
}

func TestInboundNumberFromTheToHeader(t *testing.T) {
	h := newRoutingHarness(t)
	// Carrier B sends its calls to the registered contact and names the
	// number in To.
	h.carrierB.CallIn("inbound-calls", asterisk.Party{Number: "+494066969001"},
		map[string]string{"To": "<sip:+494066969002@pbx.example>"})
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("the call for Bob's DID in To did not ring Bob")
	}
	h.carrierB.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.DID != "+494066969002" || rec.TrunkID != "2" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestUnknownDIDGoesToTheDefaultOrIsRefused(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("03023125777", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	rec := h.call("c1")
	if rec.Outcome != OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated || h.a1.Ringing() {
		t.Fatalf("unknown DID: %+v", rec)
	}
	h.assertClean()

	h2 := newRoutingHarness(t, func(r *Routing) {
		t := r.Trunks["1"]
		t.Default = Ref{Kind: DestinationExtension, ID: "bob"}
		r.Trunks["1"] = t
	})
	h2.carrierA.CallIn("03023125777", asterisk.Party{Number: "03023125999"}, nil)
	h2.settle()
	if !h2.b1.Ringing() {
		t.Fatal("the trunk's default destination does not ring")
	}
	h2.carrierA.HangUp()
	h2.assertClean()
}

func TestBlockedCallerNeverRings(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "+494066969*", Direction: "inbound"}, {Pattern: "anonymous", Direction: "both", DepartmentID: "d1"}}
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "anonymous"}, nil)
	h.settle()
	for _, id := range []string{"c1", "c2"} {
		if rec := h.call(id); rec.Outcome != OutcomeBlocked || rec.Cause != asterisk.CauseRejected {
			t.Fatalf("%s: %+v", id, rec)
		}
	}
	if h.a1.Calls() != 0 || h.a2.Calls() != 0 {
		t.Fatal("a blocked caller rang a device")
	}
	h.assertClean()
}

func TestOutboundCallPresentsTheCallerIDInTheTrunksFormat(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("040 66969123")
	h.advance(time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+494066969123" || dials[0].CallerID.Number != "+493023125001" ||
		dials[0].Variables["CALLERID(pres)"] != "allowed" {
		t.Fatalf("carrier A got %+v", dials)
	}
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("no audio between the caller and the carrier")
	}
	h.a1.HangUp()
	h.settle()
	rec := h.call("c1")
	if rec.Direction != DirectionOutbound || rec.TrunkID != "1" || rec.OutboundRuleID != "r1" || rec.CallerIDPresented != "+493023125001" ||
		rec.To.Number != "+494066969123" || rec.Outcome != OutcomeAnswered || rec.DepartmentID != "d1" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestOutboundCallerIDFallsBackToTheMainNumber(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		t := r.Trunks["1"]
		t.Enabled = false
		r.Trunks["1"] = t
	})
	// Carrier B may not present Alice's number, so it presents its main
	// number, nationally, also in P-Preferred-Identity.
	h.a1.Dial("+494066969123")
	h.advance(time.Second)
	dials := h.carrierB.Dials()
	if len(dials) != 1 || dials[0].Number != "04066969123" || dials[0].CallerID.Number != "04066969000" ||
		dials[0].Variables["PJSIP_HEADER(add,P-Preferred-Identity)"] != "<sip:04066969000@carrier-b.example>" {
		t.Fatalf("carrier B got %+v", dials)
	}
	h.a1.HangUp()
	h.assertClean()
}

func TestOutboundFailsOverOn503ButNotOn486(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("+494066969503", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("04066969503")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("503 did not fail over: A %v, B %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.TrunkID != "2" || rec.Outcome != OutcomeAnswered || len(rec.Legs) != 3 {
		t.Fatalf("record %+v", rec)
	}

	h.carrierA.SetNumber("+494066969486", fake.Behaviour{Busy: true})
	h.a1.Dial("04066969486")
	h.advance(2 * time.Second)
	if len(h.carrierB.Dials()) != 1 {
		t.Fatal("a busy number was tried on the next trunk")
	}
	if rec := h.call("c2"); rec.Outcome != OutcomeBusy || rec.Cause != asterisk.CauseBusy {
		t.Fatalf("busy: %+v", rec)
	}
	h.assertClean()
}

func TestOutboundSkipsATrunkThatIsNotRegistered(t *testing.T) {
	h := &routingHarness{}
	*h = *newRoutingHarness(t)
	h.stopEngine()
	h.cfg.TrunkDown = func(id string) bool { return id == "1" }
	h.startEngine()
	h.a1.Dial("04066969123")
	h.advance(time.Second)
	if len(h.carrierA.Dials()) != 0 || len(h.carrierB.Dials()) != 1 {
		t.Fatal("an unregistered trunk was tried")
	}
	h.a1.HangUp()
	h.settle()
	states, _ := h.eng.TrunkStates(context.Background())
	if states["1"].LastFailure != "not_registered" {
		t.Fatalf("trunk states %+v", states)
	}
	h.assertClean()
}

// An emergency call the server places for a person goes to the next line at
// once when the first is out, and their phone takes no way through a bridge
// first, as before a recording (#2787, #2810).
func TestAPlacedEmergencyCallPassesALineThatIsOut(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		// A line that is out has no endpoint in Asterisk
		out := r.Trunks["1"]
		out.ID = "9"
		r.Trunks["9"] = out
		r.Emergency.TrunkID = "9"
	})
	if _, err := h.eng.MakeCall(t.Context(), CallRequest{ExtensionID: h.alice.ID, Number: "112", Own: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a1.Answer()
	h.settle()
	if n := len(h.carrierA.Dials()) + len(h.carrierB.Dials()); n != 1 {
		t.Fatalf("the lines that are in were dialled %d times", n)
	}
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "bridge-remove") || strings.HasPrefix(a, "record") {
			t.Errorf("an emergency call: %s", a)
		}
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

func TestBlockedRefusedAndBarredNumbersNeverReachATrunk(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "+494066969666", Direction: "outbound"}}
		r.Refused = []string{"+49900"}
	})
	h.a1.Dial("04066969666")
	h.settle()
	h.a1.Dial("0900 0234567")
	h.settle()
	alice := h.alice
	alice.OutboundCalls = OutboundNational
	h.dir.AddExtension(alice)
	h.a1.Dial("0044 20 7946 0000")
	h.settle()
	for id, want := range map[string]Outcome{"c1": OutcomeBlocked, "c2": OutcomeBlocked, "c3": OutcomeBarred} {
		if rec := h.call(id); rec.Outcome != want || rec.Direction != DirectionOutbound {
			t.Errorf("%s: %s, want %s", id, rec.Outcome, want)
		}
	}
	if len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
		t.Fatal("a trunk was dialled")
	}
	h.assertClean()
}

// A rule that rewrites the number (an outside-line 0, a prefix for
// another country) is checked again with the number that goes out.
func TestRewrittenNumbersAreCheckedAgain(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.AreaCode = "30"
		r.Blocked = []Block{{Pattern: "+494066969666", Direction: "outbound"}}
		r.Refused = []string{"+49900"}
		r.Outbound = []OutboundRule{
			{ID: "uk", Prefix: "8", StripDigits: 1, Prepend: "0044", TrunkIDs: []string{"1"}},
			{ID: "outside", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"1", "2"}},
		}
	})
	alice := h.alice
	alice.OutboundCalls = OutboundNational
	h.dir.AddExtension(alice)
	ctx := context.Background()
	// Bob may call everything, Alice only numbers of the country.
	for _, c := range []struct {
		user, dialled string
		want          DecisionKind
		number        string
	}{
		{"bob", "0 0900 0234567", DecideRefused, "+499000234567"},
		{"bob", "0 040 66969666", DecideBlocked, "+494066969666"},
		{"bob", "0 040 66969123", DecideOutbound, "+494066969123"},
		{"alice", "820 7946 0000", DecideBarred, "+442079460000"},
		{"alice", "0 040 66969123", DecideOutbound, "+494066969123"},
	} {
		d, err := h.eng.Route(ctx, c.user, "", c.dialled, false)
		if err != nil || d.Kind != c.want || d.Number != c.number {
			t.Errorf("%s dials %s: %s %s, want %s %s (%v)", c.user, c.dialled, d.Kind, d.Number, c.want, c.number, err)
		}
	}
	h.b1.Dial("0" + "09000234567")
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeBlocked {
		t.Errorf("a refused range behind an outside-line 0: %s", rec.Outcome)
	}
	if len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
		t.Fatal("a trunk was dialled")
	}
	h.assertClean()
}

// An always allowed number inside a refused range goes out; the numbers
// around it and longer ones that start with it stay refused (#2695).
func TestAnAlwaysAllowedNumberIsThatOneNumber(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.AreaCode = "30"
		r.Refused = []string{"+49900", "+49xxx471"}
		r.AlwaysAllowed = []string{"+499000234567"}
	})
	for dialled, want := range map[string]DecisionKind{
		"0900 0234567": DecideOutbound, "0049 900 0234567": DecideOutbound,
		"0900 0234568": DecideRefused, "0900 02345671": DecideRefused, "0900 023456": DecideRefused,
		"0221 4710976": DecideRefused, "030 23125471": DecideOutbound,
	} {
		d, err := h.eng.Route(context.Background(), "bob", "", dialled, false)
		if err != nil || d.Kind != want {
			t.Errorf("%s: %s, want %s (%v)", dialled, d.Kind, want, err)
		}
	}
}

func TestAnonymousCallHidesTheCallerID(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("#31#04066969123")
	h.advance(time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+494066969123" || dials[0].Variables["CALLERID(pres)"] != "prohib" {
		t.Fatalf("carrier A got %+v", dials)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); !rec.Anonymous || rec.CallerIDPresented != "anonymous" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestEmergencyCallFromABarredExtensionTakesTheEmergencyRoute(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "*", Direction: "outbound"}}
		r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "2"}}
		t := r.Trunks["2"]
		t.CallLimit = 1
		r.Trunks["2"] = t
	})
	alice := h.alice
	alice.OutboundCalls = OutboundInternal
	alice.EmergencyCallerID = "+493023125009"
	h.dir.AddExtension(alice)
	// Carrier B is full: an ordinary call holds its one line.
	h.carrierB.CallIn("+494066969002", asterisk.Party{Number: "+494066969001"}, map[string]string{"To": "<sip:+494066969002@x>"})
	h.settle()
	h.b1.Answer()
	h.settle()
	// An outside-line 0 before 112, from an anonymous habit, too.
	h.a1.Dial("#31#0112")
	h.advance(time.Second)
	dials := h.carrierB.Dials()
	if len(dials) != 1 || dials[0].Number != "112" || dials[0].CallerID.Number != "04066969000" &&
		dials[0].CallerID.Number != "03023125009" || dials[0].Variables["CALLERID(pres)"] != "allowed" {
		t.Fatalf("emergency call on the department's trunk: %+v", dials)
	}
	if dials[0].CallerID.Number != "03023125009" {
		t.Fatalf("emergency caller ID %q, want the extension's in the trunk's format", dials[0].CallerID.Number)
	}
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatal("no audio on the emergency call")
	}
	h.a1.HangUp()
	h.b1.HangUp()
	h.settle()
	rec := h.call("c2")
	if !rec.Emergency || rec.Direction != DirectionEmergency || rec.To.Number != "112" || rec.TrunkID != "2" ||
		rec.Anonymous || rec.CallerIDPresented != "+493023125009" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestEmergencyCallerIDOfTheDeviceComesFirst(t *testing.T) {
	h := newRoutingHarness(t)
	h.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Name: "a1", EmergencyCallerID: "+493023125077"})
	h.a1.Dial("110")
	h.advance(time.Second)
	if d := h.carrierA.Dials(); len(d) != 1 || d[0].Number != "110" || d[0].CallerID.Number != "+493023125077" {
		t.Fatalf("carrier A got %+v", d)
	}
	h.a1.HangUp()
	h.assertClean()
}

// An emergency call tries the next trunk whatever the first one answers:
// a busy or refused emergency call is not where it ends.
func TestEmergencyCallTriesTheNextTrunkOnAnyFailure(t *testing.T) {
	for _, b := range []fake.Behaviour{{Busy: true}, {FailCause: asterisk.CauseRejected}, {FailCause: asterisk.CauseUnallocated}} {
		h := newRoutingHarness(t)
		h.carrierA.SetNumber("112", b)
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
			t.Fatalf("%+v: A %v, B %v", b, h.carrierA.Dials(), h.carrierB.Dials())
		}
		h.a1.HangUp()
		h.settle()
		if rec := h.call("c1"); !rec.Emergency || rec.TrunkID != "2" || rec.Outcome != OutcomeAnswered {
			t.Fatalf("%+v: record %+v", b, rec)
		}
		h.assertClean()
	}
}

func TestTrunkCallLimit(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		t := r.Trunks["1"]
		t.CallLimit = 1
		r.Trunks["1"] = t
	})
	h.a1.Dial("04066969123")
	h.advance(time.Second)
	// The second outside call takes the next trunk.
	h.b1.Dial("04066969124")
	h.advance(time.Second)
	if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("A %v B %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	// An inbound call over the limit is refused as busy.
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if rec := h.call("c3"); rec.Outcome != OutcomeBusy || rec.Cause != asterisk.CauseBusy {
		t.Fatalf("inbound over the limit: %+v", rec)
	}
	states, _ := h.eng.TrunkStates(context.Background())
	if states["1"].Calls != 1 || states["2"].Calls != 1 {
		t.Fatalf("trunk states %+v", states)
	}
	h.a1.HangUp()
	h.b1.HangUp()
	h.assertClean()
}

func TestDepartmentRulesAndTrunkAssignments(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.MultiCompany = true
		for id, t := range r.Trunks {
			t.Departments = map[string]int{"d1": 0}
			r.Trunks[id] = t
		}
		t := r.Trunks["1"]
		t.Departments = map[string]int{"d2": 0}
		r.Trunks["1"] = t
		r.Outbound = []OutboundRule{
			{ID: "sales", DepartmentID: "d2", TrunkIDs: []string{"1"}},
			{ID: "mobile", Prefix: "017", TrunkIDs: []string{"2"}, StripDigits: 1, Prepend: "0049"},
			{ID: "all", TrunkIDs: []string{"1", "2"}},
		}
	})
	d, err := h.eng.Route(context.Background(), "alice", "", "0171 3920042", false)
	if err != nil || d.Kind != DecideOutbound || d.RuleID != "mobile" || d.Number != "+491713920042" ||
		len(d.Trunks) != 1 || d.Trunks[0].Number != "01713920042" {
		t.Fatalf("mobile: %+v %v", d, err)
	}
	// Trunk 1 belongs to another company: it is listed, not tried.
	d, _ = h.eng.Route(context.Background(), "alice", "", "03023125999", false)
	if d.RuleID != "all" || d.Trunks[0].Skipped != SkipNotAssigned || d.Trunks[1].Skipped != "" {
		t.Fatalf("all: %+v", d)
	}
	d, _ = h.eng.Route(context.Background(), "alice", "", "202", false)
	if d.Kind != DecideInternal || d.Destination.Extension.ID != "bob" {
		t.Fatalf("internal: %+v", d)
	}
	d, _ = h.eng.Route(context.Background(), "alice", "a1", "112", true)
	if d.Kind != DecideEmergency || d.Anonymous || len(d.Trunks) == 0 || d.Trunks[0].TrunkID != "1" {
		t.Fatalf("emergency: %+v", d)
	}
	h.assertClean()
}

func TestMakeCallRingsTheExtensionThenDialsTheNumber(t *testing.T) {
	h := newRoutingHarness(t)
	id, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a2", Number: "202"})
	if err != nil || id != "c1" {
		t.Fatalf("MakeCall: %q %v", id, err)
	}
	h.settle()
	if !h.a2.Ringing() || h.a1.Ringing() || h.b1.Ringing() {
		t.Fatal("not only the chosen device rings")
	}
	if got := h.a2.ShownCaller(); got.Number != "202" {
		t.Errorf("a2 shows %+v, want the number it calls", got)
	}
	h.a2.Answer()
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("Bob does not ring after Alice took the call")
	}
	h.b1.Answer()
	h.settle()
	if !h.a2.TalksTo(h.b1) {
		t.Fatal("no audio between Alice and Bob")
	}
	if err := h.eng.HangUp(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedBySystem || rec.From.DeviceID != "a2" {
		t.Fatalf("record %+v", rec)
	}
	if err := h.eng.HangUp(context.Background(), "c1"); err != ErrCallNotFound {
		t.Fatalf("second hang-up: %v", err)
	}
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "zz", Number: "202"}); err != ErrNoDevice {
		t.Fatalf("no device: %v", err)
	}
	h.assertClean()
}

// A later feature adds a destination kind with a resolver; DIDs reach it
// like an extension.
func TestANewDestinationKindPlugsIn(t *testing.T) {
	dests := NewDestinations(30 * time.Second)
	dests.Register("announcement", ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		return &announce{media: "sound:" + ref.ID}, nil
	}))
	r := &Routing{
		Plan:   germany(t),
		Trunks: map[string]Trunk{"1": {ID: "1", Enabled: true, Inbound: true, InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]DID{"+493023125005": {Number: "+493023125005", TrunkID: "1", DepartmentID: "d1",
			Destination: Ref{Kind: "announcement", ID: "closed"}}},
	}
	h := newHarness(t, func(c *Config) { c.Routing, c.Destinations = StaticRouting{R: r}, dests })
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	carrier.CallIn("+493023125005", asterisk.Party{Number: "+493023125999"}, nil)
	h.advance(10 * time.Second)
	if !h.ast.Did("play c1-0 sound:closed") && !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "sound:closed") {
		t.Fatalf("the announcement did not play: %v", h.ast.Actions())
	}
	h.assertClean()
}

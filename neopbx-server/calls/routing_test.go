//go:build calls

package calls_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Calls between NeoPBX and the outside world. Every trunk is the carrier
// simulator; no test sends anything anywhere else (docs/call-tests.md).

func outsideUsers() []calls.Extension {
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(1),
			Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
	}
}

func outsideSetup(change func(r *engine.Routing)) calls.Setup {
	return calls.Setup{
		Extensions: outsideUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, map[string]string{carriersim.RegistrationDID(1): "alice", carriersim.AddressDID(2): "bob"})
			if change != nil {
				change(r)
			}
			return r
		},
	}
}

func TestDIDCallFromTheSimulatorRingsTheExtension(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(nil))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	number := pbx.Carrier.Phones()[0].Number
	if rec.Direction != engine.DirectionInbound || rec.DID != carriersim.RegistrationDID(1) || rec.TrunkID != calls.TrunkRegistration ||
		rec.From.Number != number || rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a1" {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestOutboundCallReachesTheSimulatorWithTheCallerID(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(nil))
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	number := pbx.Carrier.Phones()[0].Number
	out, err := pbx.Phone("a1").Dial(ctx, carriersim.National(number))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	// The rule's first trunk, the number in the trunk's national form,
	// Alice's own number in E.164 in From and P-Asserted-Identity.
	if sim.Trunk != carriersim.Address || sim.Number != carriersim.National(number) || sim.CallerNumber != carriersim.AddressDID(1) ||
		!strings.Contains(sim.FromHeader, carriersim.AddressDID(1)) || !strings.Contains(sim.PAI, carriersim.AddressDID(1)) {
		t.Errorf("the simulator saw %+v", sim)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Direction != engine.DirectionOutbound || rec.TrunkID != calls.TrunkAddress || rec.CallerIDPresented != carriersim.AddressDID(1) ||
		rec.To.Number != number || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestAnonymousCallHidesTheNumberAtTheSimulator(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(nil))
	ctx := pbx.Context()
	tone := phonefarm.Tones[5]
	out, err := pbx.Phone("a1").Dial(ctx, "#31#"+carriersim.National(carriersim.ToneNumber(tone)))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, tone))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if !strings.Contains(strings.ToLower(sim.FromHeader), "anonymous") || !strings.Contains(sim.Privacy, "id") ||
		strings.Contains(sim.FromHeader, carriersim.AddressDID(1)) {
		t.Errorf("the simulator saw From %q, Privacy %q", sim.FromHeader, sim.Privacy)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.Anonymous || rec.CallerIDPresented != "anonymous" {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestOutboundFailsOverOn503AndNotOn486(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(nil))
	ctx := pbx.WaitRegistered()
	failing := carriersim.National(carriersim.FailingNumber(503))
	out, err := pbx.Phone("a1").Dial(ctx, failing)
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	tried := map[carriersim.Trunk]bool{}
	for _, r := range waitRecords(t, pbx, placedCalls(2, failing)) {
		if r.Source == "pbx" && r.Number == failing {
			tried[r.Trunk] = true
		}
	}
	// 503 on the first trunk: the second one is tried too.
	if !tried[carriersim.Address] || !tried[carriersim.Registration] || rec.Outcome != engine.OutcomeTrunksFailed {
		t.Errorf("tried %v, outcome %s", tried, rec.Outcome)
	}

	busy := carriersim.National(carriersim.BusyNumber(1))
	out, err = pbx.Phone("a1").Dial(ctx, busy)
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	n := 0
	for _, r := range waitRecords(t, pbx, placedCalls(1, busy)) {
		if r.Source == "pbx" && r.Number == busy {
			n++
		}
	}
	if n != 1 || rec.Outcome != engine.OutcomeBusy {
		t.Errorf("a busy number went to %d trunks, outcome %s", n, rec.Outcome)
	}
	pbx.AssertIdle(ctx)
}

// One number of a refused range is always allowed: a call to it reaches the
// provider, and one to its neighbour does not (#2695).
func TestAnAlwaysAllowedNumberOfARefusedRangeReachesTheProvider(t *testing.T) {
	t.Parallel()
	tone := phonefarm.Tones[4]
	allowed, refused := carriersim.ToneNumber(tone), carriersim.ToneNumber(phonefarm.Tones[3])
	pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) {
		r.Refused, r.AlwaysAllowed = []string{allowed[:len(allowed)-2]}, []string{allowed}
		if !strings.HasPrefix(refused, r.Refused[0]) {
			t.Errorf("%s is not in the range of %s", refused, allowed)
		}
	}))
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, carriersim.National(refused))
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeBlocked {
		t.Errorf("the range's number: outcome %s", rec.Outcome)
	}
	out, err = pbx.Phone("a1").Dial(ctx, carriersim.National(allowed))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, tone))
	must(t, out.Hangup(ctx))
	rec, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.To.Number != allowed {
		t.Errorf("the allowed number: %+v", rec)
	}
	var got []string
	for _, r := range waitRecords(t, pbx, placedCalls(1, "")) {
		if r.Source == "pbx" {
			got = append(got, r.Number)
		}
	}
	if len(got) != 1 || got[0] != carriersim.National(allowed) {
		t.Errorf("the provider got calls to %v, want the allowed number alone", got)
	}
	pbx.AssertIdle(ctx)
}

func TestBlockedNumberNeverReachesATrunk(t *testing.T) {
	t.Parallel()
	blocked := carriersim.ToneNumber(phonefarm.Tones[3])
	pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) {
		r.Blocked = []engine.Block{{Pattern: blocked, Direction: "outbound"}}
	}))
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, carriersim.National(blocked))
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeBlocked {
		t.Errorf("outcome %s", rec.Outcome)
	}
	for _, r := range waitRecords(t, pbx, placedCalls(0, "")) {
		if r.Source == "pbx" {
			t.Errorf("the simulator got a call: %+v", r)
		}
	}
	pbx.AssertIdle(ctx)
}

func TestEmergencyCallFromABarredDeviceThroughTheEngine(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(func(r *engine.Routing) {
		r.Blocked = []engine.Block{{Pattern: "*", Direction: "outbound"}}
	})
	setup.Extensions[0].OutboundCalls = engine.OutboundInternal
	setup.Extensions[0].Devices[0].EmergencyCallerID = aliceEmergencyCallerID
	setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "operator"}}, EmergencyOperator: "operator"}
	pbx := calls.Start(t, setup)
	ctx := pbx.Context()
	operator, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "operator")
	must(t, err)
	a1 := pbx.Phone("a1")
	// An outside-line 0 before 112, as people dial out of habit.
	out, err := a1.Dial(ctx, "0112")
	must(t, err)
	in, err := operator.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, operator.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() })
	must(t, err)
	if sim.Number != "112" || sim.Trunk != carriersim.Address || sim.CallerNumber != aliceEmergencyCallerID ||
		!strings.Contains(sim.PAI, aliceEmergencyCallerID) {
		t.Errorf("the emergency sink saw %+v", sim)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.Emergency || rec.Direction != engine.DirectionEmergency || rec.To.Number != "112" || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestTrunkCallLimitSendsTheNextCallToTheNextTrunk(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) {
		tr := r.Trunks[calls.TrunkAddress]
		tr.CallLimit = 1
		r.Trunks[calls.TrunkAddress] = tr
	}))
	ctx := pbx.WaitRegistered()
	n1 := carriersim.National(carriersim.RingingNumber(1))
	first, err := pbx.Phone("a1").Dial(ctx, n1)
	must(t, err)
	must(t, first.WaitRinging(ctx))
	firstRec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool {
		return r.Source == "pbx" && r.Number == n1
	})
	must(t, err)
	n2 := carriersim.National(carriersim.RingingNumber(2))
	second, err := pbx.Phone("b1").Dial(ctx, n2)
	must(t, err)
	must(t, second.WaitRinging(ctx))
	secondRec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool {
		return r.Source == "pbx" && r.Number == n2
	})
	must(t, err)
	if firstRec.Trunk != carriersim.Address || secondRec.Trunk != carriersim.Registration {
		t.Errorf("trunks: first=%s second=%s", firstRec.Trunk, secondRec.Trunk)
	}
	must(t, first.Hangup(ctx))
	must(t, second.Hangup(ctx))
	for _, id := range []string{"c1", "c2"} {
		if _, err := pbx.WaitEnded(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	pbx.AssertIdle(ctx)
}

// In multi-company mode an emergency call tries its company's own lines
// first and another company's line only as a last resort (decision P71,
// #884). The simulator's emergency sink refuses every call on the
// registration trunk with 503, so its records show each line a call tried,
// in order. The server has no emergency line of its own.
//
//   - Alice's company may use reg, Ben's company addr: Alice's call tries
//     reg, her own, and then addr, which only Ben's company may use.
//   - Carol's company has a line, but it is off: her call takes addr.
//   - Dave's company uses addr and chose reg as its emergency line: the
//     chosen line comes first.
//   - Erin's company has no line at all: her call takes the lines of other
//     companies in id order, addr first.
func TestEmergencyCallsTryTheCompanysOwnLinesFirst(t *testing.T) {
	t.Parallel()
	callers := []struct {
		id, dept, callerID string
		want               []carriersim.Trunk
	}{
		{"alice", "d1", "+493023125201", []carriersim.Trunk{carriersim.Registration, carriersim.Address}},
		{"carol", "d3", "+493023125203", []carriersim.Trunk{carriersim.Address}},
		{"dave", "d4", "+493023125204", []carriersim.Trunk{carriersim.Registration, carriersim.Address}},
		{"erin", "d5", "+493023125205", []carriersim.Trunk{carriersim.Address}},
	}
	var exts []calls.Extension
	for i, c := range callers {
		exts = append(exts, calls.Extension{ID: c.id, Number: fmt.Sprintf("2%02d", i+1), Name: c.id, DepartmentID: c.dept,
			EmergencyCallerID: c.callerID, Devices: []calls.Device{{ID: c.id[:1] + "1"}}})
	}
	pbx := calls.Start(t, calls.Setup{
		Extensions: exts,
		Carrier:    &carriersim.Options{RefuseEmergency: carriersim.Registration, RefuseEmergencyCode: 503},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			r.MultiCompany = true
			r.Emergency = engine.EmergencyRoute{}
			assign := func(id string, depts ...string) {
				tr := r.Trunks[id]
				tr.Departments = map[string]int{}
				for _, d := range depts {
					tr.Departments[d] = 0
				}
				r.Trunks[id] = tr
			}
			assign(calls.TrunkAddress, "d2", "d4")
			assign(calls.TrunkRegistration, "d1")
			r.Trunks["off"] = engine.Trunk{ID: "off", Name: "off", Departments: map[string]int{"d3": 0}}
			r.DepartmentEmergency = map[string]engine.EmergencyRoute{"d4": {TrunkID: calls.TrunkRegistration}}
			return r
		},
	})
	pbx.WaitRegistered()
	for i, c := range callers {
		ctx := pbx.Context()
		out, err := pbx.Phone(c.id[:1]+"1").Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, out.Hangup(ctx))
		rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+1))
		must(t, err)
		if !rec.Emergency || rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("%s: record %+v", c.id, rec)
		}
		recs := waitRecords(t, pbx, answeredEmergencies(i+1))
		var tried []carriersim.Trunk
		for _, r := range recs {
			if r.Emergency() && r.CallerNumber == c.callerID {
				tried = append(tried, r.Trunk)
			}
		}
		if !slices.Equal(tried, c.want) {
			t.Errorf("%s's emergency call tried %v, want %v", c.id, tried, c.want)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

// An emergency call over the carrier simulator's two lines with the
// address line's outgoing calls off (#1997): the registration line goes
// first though its id sorts after; when it refuses, the call takes the
// address line; and with the address line alone it still goes out there.
func TestEmergencyCallsTryALineWithOutgoingCallsOffLast(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		refuse carriersim.Trunk
		alone  bool
		want   []carriersim.Trunk
	}{
		{"the other line first", "", false, []carriersim.Trunk{carriersim.Registration}},
		{"after the other line failed", carriersim.Registration, false, []carriersim.Trunk{carriersim.Registration, carriersim.Address}},
		{"the only line", "", true, []carriersim.Trunk{carriersim.Address}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, calls.Setup{
				Extensions: []calls.Extension{{ID: "alice", Number: "201", Name: "Alice", EmergencyCallerID: "+493023125201",
					Devices: []calls.Device{{ID: "a1"}}}},
				Carrier: &carriersim.Options{RefuseEmergency: tc.refuse, RefuseEmergencyCode: 503},
				Routing: func(p *calls.PBX) *engine.Routing {
					r := calls.SimRouting(p, nil)
					r.Emergency = engine.EmergencyRoute{}
					tr := r.Trunks[calls.TrunkAddress]
					tr.Outbound = false
					r.Trunks[calls.TrunkAddress] = tr
					if tc.alone {
						delete(r.Trunks, calls.TrunkRegistration)
					}
					return r
				},
			})
			ctx := pbx.WaitRegistered()
			out, err := pbx.Phone("a1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if !rec.Emergency || rec.Outcome != engine.OutcomeAnswered {
				t.Errorf("record %+v", rec)
			}
			recs := waitRecords(t, pbx, answeredEmergencies(1))
			var tried []carriersim.Trunk
			for _, r := range recs {
				if r.Emergency() {
					tried = append(tried, r.Trunk)
					// The last-resort line sends the emergency caller ID too
					if r.CallerNumber != "+493023125201" {
						t.Errorf("%s sent %s, want the emergency caller ID", r.Trunk, r.CallerNumber)
					}
				}
			}
			if !slices.Equal(tried, tc.want) {
				t.Errorf("the emergency call tried %v, want %v", tried, tc.want)
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// While a connection test holds a line, the provider may refuse calls on
// it for a few seconds (the test sends its sign-in again). An outside
// call refused there with 403 tries the rule's next line, as it would for
// a line that is down; without the hold a 403 ends the call, and a busy
// number or one that does not exist ends it under the hold too (#899).
func TestARefusalOnALineUnderTestTakesTheNextLine(t *testing.T) {
	t.Parallel()
	holds := pbx.NewControlOnly(nil, nil)
	// Alice's own number is on the address line, so that line goes
	// first whatever the rule's order (#1076); the test holds it.
	setup := outsideSetup(func(r *engine.Routing) {
		r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkRegistration, calls.TrunkAddress}}}
	})
	setup.Engine = func(_ *calls.PBX, cfg *engine.Config) { cfg.TrunkHeld = holds.TrunkHeld }
	p := calls.Start(t, setup)
	ctx := p.WaitRegistered()
	// The lines a number was tried on, once want calls to it were placed
	tried := func(number string, want int) []carriersim.Trunk {
		t.Helper()
		var out []carriersim.Trunk
		for _, r := range waitRecords(t, p, placedCalls(want, number)) {
			if r.Source == "pbx" && r.Number == number {
				out = append(out, r.Trunk)
			}
		}
		return out
	}
	call := func(id, number string) engine.CallRecord {
		t.Helper()
		out, err := p.Phone("a1").Dial(ctx, carriersim.National(number))
		must(t, err)
		must(t, out.WaitEnded(ctx))
		rec, err := p.WaitEnded(ctx, id)
		must(t, err)
		return rec
	}
	refused := carriersim.FailingNumber(403)
	release := holds.HoldTrunk(engine.TrunkEndpointPrefix + calls.TrunkAddress)
	rec := call("c1", refused)
	if got := tried(carriersim.National(refused), 2); !slices.Equal(got, []carriersim.Trunk{carriersim.Address, carriersim.Registration}) {
		t.Errorf("a 403 on the held line tried %v (outcome %s)", got, rec.Outcome)
	}
	busy := carriersim.BusyNumber(2)
	rec = call("c2", busy)
	if got := tried(carriersim.National(busy), 1); !slices.Equal(got, []carriersim.Trunk{carriersim.Address}) || rec.Outcome != engine.OutcomeBusy {
		t.Errorf("a busy number on the held line tried %v (outcome %s)", got, rec.Outcome)
	}
	// A number that does not exist is no refusal of the line.
	unknown := carriersim.FailingNumber(404)
	rec = call("c3", unknown)
	if got := tried(carriersim.National(unknown), 1); !slices.Equal(got, []carriersim.Trunk{carriersim.Address}) {
		t.Errorf("a 404 on the held line tried %v (outcome %s)", got, rec.Outcome)
	}
	release()
	before := len(tried(carriersim.National(refused), 2))
	call("c4", refused)
	if got := tried(carriersim.National(refused), before+1); len(got) != before+1 || got[len(got)-1] != carriersim.Address {
		t.Errorf("a 403 without a hold tried %v", got[before:])
	}
	p.AssertIdle(ctx)
}

// A phone at a site with an emergency caller ID of its own shows that
// number on an emergency call (#1859); a phone of the same department at
// no site shows the server's.
func TestAPhoneAtASiteShowsTheSitesNumberOnAnEmergencyCall(t *testing.T) {
	t.Parallel()
	const site = "+494066969900"
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1",
				Devices: []calls.Device{{ID: "a1", AtSite: true, SiteDepartment: "d1", SiteEmergencyCallerID: site}}},
			{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier: &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
	})
	pbx.WaitRegistered()
	for _, c := range []struct{ phone, want string }{{"a1", site}, {"b1", calls.DefaultEmergencyCallerID}} {
		ctx := pbx.Context()
		out, err := pbx.Phone(c.phone).Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		must(t, out.Hangup(ctx))
		if _, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() && r.Ended() && r.CallerNumber == c.want }); err != nil {
			t.Fatalf("%s's emergency call: %v", c.phone, err)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

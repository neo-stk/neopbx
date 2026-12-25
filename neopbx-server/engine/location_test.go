package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

const fifthAvenue = `country="US", A1="NY", A3="New York", RD="Fifth Avenue"`

// locationHarness is a server whose line A takes locations. The phone a1 has
// one, b1 has none.
func locationHarness(t *testing.T) (*routingHarness, *fake.Phone) {
	t.Helper()
	h := newRoutingHarnessWith(t, func(c *Config) {
		c.EmergencyLocation = func(id string) string { return map[string]string{"a1": fifthAvenue}[id] }
	})
	line := h.r.Trunks["1"]
	line.SendsLocation = true
	h.r.Trunks["1"] = line
	return h, h.ast.AddPhone("trk-1"+LocationSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
}

// A call to 112 carries the caller's location over the line's endpoint for it,
// and one from a phone without a location goes out as it always did.
func TestAnEmergencyCallCarriesTheCallersLocation(t *testing.T) {
	h, withLocation := locationHarness(t)
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(withLocation) || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("with a location: %v, without: %v", withLocation.Dials(), h.carrierA.Dials())
	}
	if v := withLocation.Dials()[0].Variables; v["GEOLOC_PROFILE(location_info)"] != fifthAvenue || v["GEOLOC_PROFILE(format)"] != "civicAddress" {
		t.Errorf("the call carries %v", v)
	}
	if rec := h.call("c1"); rec.TrunkID != "1" || !rec.Emergency {
		t.Errorf("record %+v", rec)
	}
	h.a1.HangUp()
	h.settle()
	h.b1.Dial("112")
	h.advance(2 * time.Second)
	if len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 1 {
		t.Fatalf("without a location: %v, %v", withLocation.Dials(), h.carrierA.Dials())
	}
	for k := range h.carrierA.Dials()[0].Variables {
		if strings.HasPrefix(k, "GEOLOC") {
			t.Errorf("it carries %s", k)
		}
	}
	h.b1.HangUp()
	h.settle()
	// An ordinary call never says where somebody is
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	if len(withLocation.Dials()) != 1 {
		t.Error("an ordinary call carries the location")
	}
	h.a1.HangUp()
	h.assertClean()
}

// A provider that does not take the call with the location gets it once more
// without, at once and before the next line, whatever it answered: a refusal of
// the whole call may mean only the location. Busy goes to the next line.
func TestALineThatRefusesTheLocationGetsTheCallWithoutIt(t *testing.T) {
	for _, c := range []struct {
		name  string
		b     fake.Behaviour
		again bool
	}{
		{"415", fake.Behaviour{FailCause: asterisk.CauseInterworking}, true},
		{"420", fake.Behaviour{FailCause: asterisk.CauseNoRoute}, true},
		{"488", fake.Behaviour{FailCause: 58}, true},
		{"503", fake.Behaviour{FailCause: asterisk.CauseCongestion}, true},
		{"501", fake.Behaviour{FailCause: 29}, true},
		{"403, 603, 401", fake.Behaviour{FailCause: asterisk.CauseRejected}, true},
		{"404, 604", fake.Behaviour{FailCause: asterisk.CauseUnallocated}, true},
		{"484", fake.Behaviour{FailCause: 28}, true},
		{"410", fake.Behaviour{FailCause: 22}, true},
		{"480 before anything rang", fake.Behaviour{FailCause: asterisk.CauseNoAnswer}, true},
		{"busy", fake.Behaviour{Busy: true}, false},
		{"486", fake.Behaviour{FailCause: asterisk.CauseBusy}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, withLocation := locationHarness(t)
			withLocation.SetNumber("112", c.b)
			h.a1.Dial("112")
			h.advance(2 * time.Second)
			want, next := h.carrierA, 0
			if !c.again {
				want, next = h.carrierB, 1
			}
			if len(withLocation.Dials()) != 1 || !h.a1.TalksTo(want) || len(h.carrierB.Dials()) != next {
				t.Fatalf("with the location %v, without %v, next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// Asterisk without the endpoint for locations, as when its module is not
// there, costs the call nothing: it goes out over the line itself.
func TestAnEmergencyCallNeedsNoEndpointForLocations(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.EmergencyLocation = func(string) string { return fifthAvenue } })
	line := h.r.Trunks["1"]
	line.SendsLocation = true
	h.r.Trunks["1"] = line
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("the line %v, the next one %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// Both attempts share the line's time: a provider that fails the call with
// the location late leaves the next line no later than today.
func TestTheAttemptWithTheLocationCostsNoTimeOfItsOwn(t *testing.T) {
	h, withLocation := locationHarness(t)
	h.r.EmergencyRing = 10 * time.Second
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: 7 * time.Second, FailCause: asterisk.CauseCongestion})
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(9 * time.Second)
	if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after 9 s: the line %v, the next one %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.advance(2 * time.Second)
	if len(h.carrierB.Dials()) != 1 {
		t.Fatalf("after 11 s the call has not reached the next line: %v", h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// An emergency call that carries a location stays the line's over a restart of
// the engine, also without the snapshot of the engine before.
func TestAnEmergencyCallWithALocationIsTakenOver(t *testing.T) {
	for _, snapshot := range []bool{true, false} {
		h, withLocation := locationHarness(t)
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		ctx := t.Context()
		h.stopEngine()
		if !snapshot {
			app, err := h.ast.Application(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range app.Channels {
				if err := h.ast.SetGlobalVariable(ctx, SnapshotVar(id), ""); err != nil {
					t.Fatal(err)
				}
			}
		}
		h.startEngine()
		h.ast.Disconnect()
		h.ast.Reconnect()
		h.settle()
		h.advance(5 * time.Second)
		if live := h.liveCalls(); !h.a1.TalksTo(withLocation) || len(live) != 1 || !live[0].Emergency {
			t.Fatalf("snapshot %v: live calls %+v, left %v", snapshot, live, h.ast.Leftovers())
		}
		if states, _ := h.eng.TrunkStates(ctx); states["1"].Calls != 1 {
			t.Errorf("snapshot %v: trunk states %+v, want the call on line 1", snapshot, states)
		}
		h.a1.HangUp()
		h.assertClean()
	}
}

// A provider that sends nothing back at all to the call with the location, not
// even that it tries, gets it without after four seconds; the call does not
// wait for the end of the line's time (#2696).
func TestASilentLineGetsTheCallWithoutTheLocation(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true})
	h.a1.Dial("112")
	h.advance(3 * time.Second)
	if len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("after 3 s: with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after 6 s: without the location %v, next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A provider that said it is working on the call keeps it for the line's whole
// time, however long it takes to ring.
func TestALineThatWorksOnTheCallIsNotCutShort(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: 12 * time.Second, AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(14 * time.Second)
	if !h.a1.TalksTo(withLocation) || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// An engine that takes the call over goes on asking.
func TestASilentLineIsLeftAfterATakeover(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true})
	h.a1.Dial("112")
	h.advance(time.Second)
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(7 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("with the location %v, without %v, next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The only line refuses the call with the location: the caller reaches the
// emergency service over it all the same, and hears no announcement (#2696).
func TestTheOnlyLineRefusesTheLocation(t *testing.T) {
	h, withLocation := locationHarness(t)
	other := h.r.Trunks["2"]
	other.Enabled = false
	h.r.Trunks["2"] = other
	withLocation.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseRejected})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(withLocation.Dials()) != 1 || !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 {
		t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A line that rang and got no answer is no refusal: once is enough there.
func TestALineThatRangGetsNoSecondAttempt(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !withLocation.Refuse(asterisk.CauseNoAnswer) {
		t.Fatal("the line has no call")
	}
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 0 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("without the location %v, the next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The provider says that it tries (100) and nothing more. Once the line's time
// is over the call goes to the next line, not to the same one with no time left.
// When that fails too, the call comes back to the first line without the
// location, which may be what it swallowed, also over a restart of the engine
// (#2696).
func TestALineThatOnlyTriesLeavesTheCallToTheNextLine(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("restart %v", restart), func(t *testing.T) { onlyTries(t, restart) })
	}
}

func onlyTries(t *testing.T, restart bool) {
	h, withLocation := locationHarness(t)
	h.r.EmergencyRing = 15 * time.Second
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{RespondAfter: 5 * time.Second, FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(14 * time.Second)
	if len(withLocation.Dials()) != 1 || len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after 14 s: with the location %v, without %v, the next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.advance(2 * time.Second)
	if len(h.carrierB.Dials()) != 1 || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("after 16 s: without the location %v, the next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	if restart {
		h.stopEngine()
		h.startEngine()
		h.ast.Disconnect()
		h.ast.Reconnect()
		h.settle()
	}
	h.advance(8 * time.Second)
	if len(withLocation.Dials()) != 1 || !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("back on the first line: with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

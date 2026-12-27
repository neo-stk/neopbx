package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// oneLine leaves the server its line A only.
func oneLine(h *routingHarness) { delete(h.r.Trunks, "2") }

// The line refuses the location while Asterisk answers nothing, and that is read
// only after the line's time. The call still goes to that line without the
// location: after the next line failed, or at once when there is no other.
func TestARefusedLocationReadAfterTheRingTime(t *testing.T) {
	for _, one := range []bool{false, true} {
		t.Run(map[bool]string{false: "another line", true: "the only line"}[one], func(t *testing.T) {
			h, withLocation := locationHarness(t)
			ring := DefaultEmergencyRing
			if one {
				oneLine(h)
				ring = h.eng.cfg.OutboundRingTimeout
			}
			port := &heldReads{Port: h.ast}
			h.stopEngine()
			h.cfg.CommandTimeout, h.cfg.Asterisk = 50*time.Millisecond, port
			h.startEngine()
			withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
			h.carrierB.SetNumber("112", fake.Behaviour{RespondAfter: 2 * time.Second, FailCause: asterisk.CauseCongestion})
			h.a1.Dial("112")
			h.settle()
			line := lineChannelAt(h, LocationSuffix)
			h.advance(ring - 3*time.Second)
			h.ast.HoldEvents(line)
			port.hold(1000, true)
			withLocation.Refuse(asterisk.CauseRejected)
			h.advance(5 * time.Second)
			port.goOn()
			h.ast.ReleaseEvents(line)
			h.advance(10 * time.Second)
			next := 1
			if one {
				next = 0
			}
			if !h.a1.TalksTo(h.carrierA) || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != next {
				t.Fatalf("with the location %d dials, without %d, the next line %d, record %+v",
					len(withLocation.Dials()), len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.call("c1"))
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// heldSign is an Asterisk that is slow to tell whether the provider said anything.
type heldSign struct {
	asterisk.Port
	mu      sync.Mutex
	asked   int
	release chan struct{}
}

func (p *heldSign) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	if name == "HANGUPCAUSE_KEYS()" {
		p.mu.Lock()
		p.asked++
		p.mu.Unlock()
		select {
		case <-p.release:
		case <-ctx.Done():
			return "", &asterisk.Error{Op: "ask", Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
		}
	}
	return p.Port.Variable(ctx, id, name)
}

// Nothing came back from the line, and Asterisk tells so only after the line's
// time, before it tells whether the line is up. The next line gets the call once,
// and the first one again without the location.
func TestASilentLineToldAfterItsRingTime(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true, UnreachableAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{RespondAfter: 2 * time.Second, FailCause: asterisk.CauseCongestion})
	reads := &heldReads{Port: h.ast}
	sign := &heldSign{Port: reads, release: make(chan struct{})}
	h.stopEngine()
	h.cfg.Asterisk = sign
	h.startEngine()
	h.a1.Dial("112")
	h.settle()
	h.clk.Advance(locationSilence)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		sign.mu.Lock()
		asked := sign.asked
		sign.mu.Unlock()
		if asked > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("Asterisk was not asked whether the provider said anything")
		}
	}
	reads.hold(1, true)
	h.clk.Advance(DefaultEmergencyRing - locationSilence)
	reads.waitAsked(t, 1)
	close(sign.release)
	h.handled()
	reads.goOn()
	h.settle()
	h.advance(10 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("with the location %d dials, without %d, the next line %d, record %+v",
			len(withLocation.Dials()), len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.call("c1"))
	}
	h.a1.HangUp()
	h.assertClean()
}

// The last line rings without the location, because Asterisk could not dial with
// it. Asterisk's own limit leaves an Asterisk that stands still at the end of the
// ring time as long to go on there as on any last line.
func TestTheLastLineWithoutTheLocationOutlastsASilentAsterisk(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.EmergencyLocation = func(string) string { return fifthAvenue } })
	line := h.r.Trunks["1"]
	line.SendsLocation = true
	h.r.Trunks["1"] = line
	oneLine(h)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	port := &heldReads{Port: h.ast}
	h.stopEngine()
	h.cfg.CommandTimeout, h.cfg.Asterisk = 50*time.Millisecond, port
	h.startEngine()
	h.a1.Dial("112")
	h.settle()
	h.advance(h.eng.cfg.OutboundRingTimeout - time.Second)
	port.hold(1000, true)
	h.advance(10 * time.Second)
	h.carrierA.Answer()
	port.goOn()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 {
		t.Fatalf("the line that answered is not connected: %d dials, record %+v", len(h.carrierA.Dials()), h.call("c1"))
	}
	h.a1.HangUp()
	h.assertClean()
}

// A leg with the location at a line's second server is found only after the
// takeover. When that server fails, the line's first server is next.
func TestALateLegWithTheLocationAtTheSecondServer(t *testing.T) {
	h, first := locationHarness(t)
	first.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	line := h.r.Trunks["2"]
	line.SendsLocation = true
	h.r.Trunks["2"] = line
	second := secondServerOf(h, "2")
	withLocation := h.ast.AddPhone(TrunkEndpointPrefix+"2"+SecondServerSuffix+LocationSuffix, asterisk.Party{}, fake.Behaviour{})
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	h.restart(func() {
		first.HangUp()
		strayLegOn(t, h, "2"+SecondServerSuffix+LocationSuffix)
		h.ast.FailVariableReads("c1-9", 3)
	})
	h.advance(5 * time.Second)
	if withLocation.Calls() != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("the leg is not the call's: %v", h.ast.Leftovers())
	}
	withLocation.Refuse(asterisk.CauseRejected)
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierB) || len(withLocation.Dials()) != 1 || len(second.Dials()) != 0 {
		t.Fatalf("the first server %d dials, the second %d with the location and %d without: %v",
			len(h.carrierB.Dials()), len(withLocation.Dials()), len(second.Dials()), h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// The line leg read late after a restart had the call with the location, and its
// provider refuses it: the line gets the call without the location at once, not the
// same one again.
func TestALateLegThatRefusesTheLocation(t *testing.T) {
	h, first := locationHarness(t)
	first.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	line := h.r.Trunks["2"]
	line.SendsLocation = true
	h.r.Trunks["2"] = line
	withLocation := h.ast.AddPhone(TrunkEndpointPrefix+"2"+LocationSuffix, asterisk.Party{}, fake.Behaviour{})
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	h.restart(func() {
		first.HangUp()
		strayLegOn(t, h, "2"+LocationSuffix)
		h.ast.FailVariableReads("c1-9", 3)
	})
	h.advance(5 * time.Second)
	if withLocation.Calls() != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("the leg is not the call's: %v", h.ast.Leftovers())
	}
	withLocation.Refuse(asterisk.CauseRejected)
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierB) || len(withLocation.Dials()) != 1 {
		t.Fatalf("line 2 has %d dials with the location and %d without: %v", len(withLocation.Dials()), len(h.carrierB.Dials()), h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

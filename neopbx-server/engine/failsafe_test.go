package engine

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// downDirectory is a directory that cannot answer: the store was never
// read.
type downDirectory struct{ *MemoryDirectory }

var errNoStore = errors.New("the store could not be read yet")

func (downDirectory) DeviceByResource(context.Context, string) (Device, error) {
	return Device{}, errNoStore
}

type downRouting struct{}

func (downRouting) Routing(context.Context) (*Routing, error) { return nil, errNoStore }

// A call the engine cannot route for want of data goes to Asterisk's
// failsafe, which passes emergency numbers, instead of being refused.
func TestACallWithoutDirectoryGoesToTheFailsafe(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*Config)
	}{
		{"no directory", func(c *Config) { c.Directory = downDirectory{c.Directory.(*MemoryDirectory)} }},
		{"no routing", func(c *Config) { c.Routing = downRouting{} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, c.change)
			alice := h.user("alice", "201", "Alice Example")
			a1 := h.device(alice, "a1", fake.Behaviour{})
			ch := a1.Dial("112")
			h.settle()
			want := "continue " + string(ch) + " neopbx-failsafe-devices,112,1"
			if !h.ast.Did(want) {
				t.Fatalf("the call did not go to the failsafe: %v", h.ast.Actions())
			}
			for _, a := range h.ast.Actions() {
				if strings.HasPrefix(a, "hangup "+string(ch)) {
					t.Fatalf("the engine hung up the call it handed over: %v", h.ast.Actions())
				}
			}
			rec := h.call("c1")
			if rec.Outcome != OutcomeFailsafe || rec.Legs[0].Result != LegFailsafe || rec.To.Number != "112" {
				t.Fatalf("record %+v", rec)
			}
			a1.HangUp()
			h.assertClean()
		})
	}
}

// flakyRouting answers r until down is set.
type flakyRouting struct {
	r    *Routing
	down *atomic.Bool
}

func (f flakyRouting) Routing(context.Context) (*Routing, error) {
	if f.down.Load() {
		return nil, errNoStore
	}
	return f.r, nil
}

// An emergency call the failsafe takes is journalled as one, judged as the
// failsafe reads the number: after a company's outside line, by a
// department's own country, and with the routing data the engine read
// before the store went away (#329). Other numbers stay ordinary.
func TestAnEmergencyCallTheFailsafeTakesIsJournalledAsOne(t *testing.T) {
	for _, tc := range []struct {
		name, dialled, to string
		emergency         bool
		noDirectory       bool
	}{
		{"no directory", "112", "112", true, true},
		{"after an outside line", "9112", "112", true, true},
		{"the department's country", "133", "133", true, true},
		{"routing read before it went away", "110", "110", true, false},
		{"not an emergency number", "03023125999", "03023125999", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Routing{Plan: germany(t), Outbound: []OutboundRule{{ID: "r1", Prefix: "9", StripDigits: 1}},
				DepartmentCountry: map[string]string{"d2": "AT"}}
			down := &atomic.Bool{}
			h := newHarness(t, func(c *Config) {
				c.Routing = flakyRouting{r: r, down: down}
				if tc.noDirectory {
					c.Directory = downDirectory{c.Directory.(*MemoryDirectory)}
				}
			})
			alice := h.user("alice", "201", "Alice Example")
			bob := h.user("bob", "202", "Bob Example")
			a1 := h.device(alice, "a1", fake.Behaviour{})
			h.device(bob, "b1", fake.Behaviour{})
			id := "c1"
			if !tc.noDirectory {
				// A call while the store answers, then the store goes away
				a1.Dial("202")
				h.settle()
				a1.HangUp()
				h.settle()
				down.Store(true)
				id = "c2"
			}
			ch := a1.Dial(tc.dialled)
			h.settle()
			if !h.ast.Did("continue " + string(ch) + " neopbx-failsafe-devices," + tc.dialled + ",1") {
				t.Fatalf("the call did not go to the failsafe: %v", h.ast.Actions())
			}
			rec := h.call(id)
			isEmergency := rec.Emergency && rec.Direction == DirectionEmergency
			if rec.Outcome != OutcomeFailsafe || isEmergency != tc.emergency || rec.To.Number != tc.to {
				t.Fatalf("record: outcome %s, emergency %v, direction %s, to %q", rec.Outcome, rec.Emergency, rec.Direction, rec.To.Number)
			}
			a1.HangUp()
			h.assertClean()
		})
	}
}

// An endpoint the directory does not know is refused as before: only a
// directory that cannot answer sends calls to the failsafe.
func TestAnUnknownDeviceIsStillRefused(t *testing.T) {
	h := newHarness(t)
	stranger := h.ast.AddPhone(EndpointPrefix+"zz", asterisk.Party{Number: "299"}, fake.Behaviour{})
	ch := stranger.Dial("112")
	h.settle()
	if h.ast.Did("continue " + string(ch) + " neopbx-failsafe-devices,112,1") {
		t.Fatal("an unknown device reached the failsafe through the engine")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeFailed {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

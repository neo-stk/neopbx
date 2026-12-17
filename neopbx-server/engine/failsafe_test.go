package engine

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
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
		change func(*Config, *atomic.Bool)
	}{
		{"no directory", func(c *Config, _ *atomic.Bool) {
			c.Directory = downDirectory{c.Directory.(*MemoryDirectory)}
			c.Routing = StaticRouting{R: &Routing{Plan: germany(t)}}
		}},
		{"no routing", func(c *Config, down *atomic.Bool) {
			c.Routing = flakyRouting{r: &Routing{Plan: germany(t)}, down: down}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			down := &atomic.Bool{}
			down.Store(true)
			h := newHarness(t, func(cfg *Config) { c.change(cfg, down) })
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
			// The record: TestAFailsafeCall*
			a1.HangUp()
			down.Store(false)
			h.advance(2 * time.Second)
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

// flakyDirectory cannot say which device called while down is set.
type flakyDirectory struct {
	*MemoryDirectory
	down *atomic.Bool
}

func (f flakyDirectory) DeviceByResource(ctx context.Context, resource string) (Device, error) {
	if f.down.Load() {
		return Device{}, errNoStore
	}
	return f.MemoryDirectory.DeviceByResource(ctx, resource)
}

// failsafeCases are numbers dialled while the engine hands calls to the
// failsafe, with what the journal must make of them (#329): an emergency
// number after an outside line, of a department's country, after another
// country's code that hides the number, a help line as it goes out (P86),
// and an ordinary number.
var failsafeCases = []struct {
	name, country, dialled, to string
	emergency, helpLine        bool
}{
	{"emergency number", "DE", "112", "112", true, false},
	{"after an outside line", "DE", "9112", "112", true, false},
	{"the department's country", "DE", "133", "133", true, false},
	{"another country's code", "DE", "3651110", "110", true, false},
	{"North America's code", "DE", "*67112", "112", true, false},
	{"help line through an outside line", "CH", "9147", "", true, true},
	{"ordinary number", "DE", "03023125999", "03023125999", false, false},
}

func failsafeRouting(t *testing.T, country string) *Routing {
	t.Helper()
	p, err := numbering.Get(country)
	if err != nil {
		t.Fatal(err)
	}
	return &Routing{Plan: p, Outbound: []OutboundRule{{ID: "r1", Prefix: "9", StripDigits: 1}},
		DepartmentCountry: map[string]string{"d2": "AT", "d3": "FR"}}
}

func checkFailsafeRecord(t *testing.T, rec CallRecord, dialled, to string, emergency, helpLine bool) {
	t.Helper()
	isEmergency := rec.Emergency && rec.Direction == DirectionEmergency
	if rec.Outcome != OutcomeFailsafe || len(rec.Legs) == 0 || rec.Legs[0].Result != LegFailsafe || isEmergency != emergency ||
		rec.To.Number != to || rec.HelpLine != helpLine {
		t.Fatalf("%s: outcome %s, emergency %v, direction %s, to %q, help line %v", dialled, rec.Outcome, rec.Emergency, rec.Direction,
			rec.To.Number, rec.HelpLine)
	}
}

// A call the engine hands to the failsafe while it has routing data (the
// directory cannot answer) is journalled as the failsafe reads the
// number (#329).
func TestAFailsafeCallIsJournalledAsTheFailsafeReadsIt(t *testing.T) {
	for _, tc := range failsafeCases {
		t.Run(tc.name, func(t *testing.T) {
			r := failsafeRouting(t, tc.country)
			h := newHarness(t, func(c *Config) {
				c.Routing = StaticRouting{R: r}
				c.Directory = downDirectory{c.Directory.(*MemoryDirectory)}
			})
			a1 := h.device(h.user("alice", "201", "Alice Example"), "a1", fake.Behaviour{})
			ch := a1.Dial(tc.dialled)
			h.settle()
			if !h.ast.Did("continue " + string(ch) + " neopbx-failsafe-devices," + tc.dialled + ",1") {
				t.Fatalf("the call did not go to the failsafe: %v", h.ast.Actions())
			}
			checkFailsafeRecord(t, h.call("c1"), tc.dialled, tc.to, tc.emergency, tc.helpLine)
			a1.HangUp()
			h.assertClean()
		})
	}
}

// Right after a start, before the store was read once, the engine hands
// calls to the failsafe with no routing data to judge them by: the
// journal keeps such a call open, without a number, and judges it once
// the data is there, also after the call ended (#329).
func TestAFailsafeCallBeforeTheFirstReadingIsJudgedOnceTheDataIsThere(t *testing.T) {
	for _, tc := range failsafeCases {
		t.Run(tc.name, func(t *testing.T) {
			r := failsafeRouting(t, tc.country)
			down := &atomic.Bool{}
			down.Store(true)
			h := newHarness(t, func(c *Config) {
				c.Routing = flakyRouting{r: r, down: down}
				c.Directory = flakyDirectory{MemoryDirectory: c.Directory.(*MemoryDirectory), down: down}
			})
			a1 := h.device(h.user("alice", "201", "Alice Example"), "a1", fake.Behaviour{})
			ch := a1.Dial(tc.dialled)
			h.settle()
			if !h.ast.Did("continue " + string(ch) + " neopbx-failsafe-devices," + tc.dialled + ",1") {
				t.Fatalf("the call did not go to the failsafe: %v", h.ast.Actions())
			}
			h.advance(5 * time.Second)
			for _, rec := range h.journal.All() {
				if !rec.EndedAt.IsZero() || rec.To.Number != "" || rec.Emergency {
					t.Fatalf("before the data the record says: ended %v, to %q, emergency %v", rec.EndedAt, rec.To.Number, rec.Emergency)
				}
			}
			a1.HangUp()
			down.Store(false)
			h.advance(2 * time.Second)
			checkFailsafeRecord(t, h.call("c1"), tc.dialled, tc.to, tc.emergency, tc.helpLine)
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

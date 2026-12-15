package engine

import (
	"context"
	"errors"
	"strings"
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
			want := "continue " + string(ch) + " neopbx-failsafe-dispatch,112,1"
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

// An endpoint the directory does not know is refused as before: only a
// directory that cannot answer sends calls to the failsafe.
func TestAnUnknownDeviceIsStillRefused(t *testing.T) {
	h := newHarness(t)
	stranger := h.ast.AddPhone(EndpointPrefix+"zz", asterisk.Party{Number: "299"}, fake.Behaviour{})
	ch := stranger.Dial("112")
	h.settle()
	if h.ast.Did("continue " + string(ch) + " neopbx-failsafe-dispatch,112,1") {
		t.Fatal("an unknown device reached the failsafe through the engine")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeFailed {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

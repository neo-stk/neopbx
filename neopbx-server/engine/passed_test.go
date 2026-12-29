package engine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// Whom the call was passed on to since it got its destination: kept over a
// restart, and forgotten once somebody answers or the call goes elsewhere.
func TestWhoACallWasPassedOnTo(t *testing.T) {
	h := newRoutingHarness(t)
	h.device(h.user("carol", "203", "Carol"), "c1", fake.Behaviour{})
	pass := func() {
		_ = h.eng.Exec(t.Context(), func() {
			c := h.eng.calls["c1"]
			c.PassedTo(Ref{Kind: "queue", ID: "q1"})
			c.PassedTo(Ref{Kind: DestinationExtension, ID: "carol"})
			c.PassedTo(Ref{Kind: DestinationExtension, ID: "dave"})
			c.save()
		})
		h.settle()
	}
	check := func(when string, want ...string) {
		t.Helper()
		var got []string
		_ = h.eng.Exec(t.Context(), func() { got = h.eng.calls["c1"].CalledExtensions() })
		if !slices.Equal(got, want) {
			t.Errorf("%s: called at %v, want %v", when, got, want)
		}
	}
	h.a1.Dial("202")
	h.settle()
	check("dialled", "bob")
	pass()
	check("passed on", "dave", "carol", "bob")
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	check("after a restart", "dave", "carol", "bob")
	h.b1.Answer()
	h.advance(time.Second)
	check("answered", "bob")
	pass()
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "201"); err == nil {
		t.Fatal("alice transferred the call to herself")
	}
	check("a refused transfer", "dave", "carol", "bob")
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	check("transferred", "carol")
	h.a1.HangUp()
	h.settle()
}

// The lines of an emergency call stay as its own dial has them; any other
// call's have the second server after the first, once.
func TestServersLeavesTheLinesOfAnEmergencyCall(t *testing.T) {
	h := newRoutingHarness(t)
	withSecond(h, nil)
	lines := []TrunkChoice{{TrunkID: "1"}, {TrunkID: "2"}}
	_ = h.eng.Exec(t.Context(), func() {
		names := func(c *Call, in []TrunkChoice) (out []string) {
			for _, ch := range c.Servers(in) {
				out = append(out, ch.endpoint())
			}
			return out
		}
		c := &Call{e: h.eng, ID: "x"}
		if got, want := names(c, lines), []string{"trk-1", "trk-1-2", "trk-2"}; !slices.Equal(got, want) {
			t.Errorf("an outside call: %v, want %v", got, want)
		}
		if got, want := names(c, c.Servers(lines)), []string{"trk-1", "trk-1-2", "trk-2"}; !slices.Equal(got, want) {
			t.Errorf("asked twice: %v, want %v", got, want)
		}
		c.rec.Emergency = true
		if got, want := names(c, lines), []string{"trk-1", "trk-2"}; !slices.Equal(got, want) {
			t.Errorf("an emergency call: %v, want %v", got, want)
		}
	})
}
